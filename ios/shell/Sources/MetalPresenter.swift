#if canImport(Metal) && canImport(QuartzCore)
import Foundation
import Metal
import QuartzCore
import Darwin

/// A fixed, trusted pixel-transfer kernel. Web content never supplies Metal code.
/// Reads Go's premultiplied RGBA bytes, including arbitrary row padding, into
/// a drawable owned by Metal. No CGImage snapshot refers to the source mapping.
final class MetalPixelCopier {
    let device: MTLDevice
    let pipeline: MTLComputePipelineState

    init?(device: MTLDevice) {
        let source = """
        #include <metal_stdlib>
        using namespace metal;
        kernel void transfer_rgba(device const uchar *src [[buffer(0)]],
                                  constant uint4 &size [[buffer(1)]],
                                  texture2d<float, access::write> dst [[texture(0)]],
                                  uint2 p [[thread_position_in_grid]]) {
            if (p.x >= size.x || p.y >= size.y ||
                p.x >= dst.get_width() || p.y >= dst.get_height()) return;
            uint o = p.y * size.z + p.x * 4;
            dst.write(float4(src[o], src[o+1], src[o+2], src[o+3]) / 255.0, p);
        }
        """
        guard let library = try? device.makeLibrary(source: source, options: nil),
              let function = library.makeFunction(name: "transfer_rgba"),
              let pipeline = try? device.makeComputePipelineState(function: function) else { return nil }
        self.device = device
        self.pipeline = pipeline
    }

    func encode(buffer: MTLBuffer, width: Int, height: Int, stride: Int,
                texture: MTLTexture, commands: MTLCommandBuffer) -> Bool {
        guard width > 0, height > 0, width <= Wire.maxDim, height <= Wire.maxDim,
              stride >= width * 4, stride <= Wire.maxDim * 4,
              height <= buffer.length / stride,
              texture.width == width, texture.height == height,
              let encoder = commands.makeComputeCommandEncoder() else { return false }
        var size = SIMD4<UInt32>(UInt32(width), UInt32(height), UInt32(stride), 0)
        encoder.setComputePipelineState(pipeline)
        encoder.setBuffer(buffer, offset: 0, index: 0)
        encoder.setBytes(&size, length: MemoryLayout.size(ofValue: size), index: 1)
        encoder.setTexture(texture, index: 0)
        let w = min(pipeline.threadExecutionWidth, 32)
        let h = min(pipeline.maxTotalThreadsPerThreadgroup / w, 8)
        encoder.dispatchThreadgroups(MTLSize(width: (width+w-1)/w, height: (height+h-1)/h, depth: 1),
                                     threadsPerThreadgroup: MTLSize(width: w, height: h, depth: 1))
        encoder.endEncoding()
        return true
    }
}

#if canImport(UIKit)
import UIKit

/// Main-thread-only, latest-frame mailbox paced by the screen's display link.
/// A frame lease prevents slot reuse during GPU reads. A separate mapping
/// lease prevents generation unmapping while a cached MTLBuffer exists.
final class MetalPresenter {
    private final class Frame {
        let buffer: MTLBuffer
        let width: Int
        let height: Int
        let stride: Int
        private let release: () -> Void

        init(buffer: MTLBuffer, set: BufferSet, release: @escaping () -> Void) {
            self.buffer = buffer
            width = set.width
            height = set.height
            stride = set.stride
            self.release = release
        }

        deinit { release() }
    }

    private final class TickTarget: NSObject {
        weak var owner: MetalPresenter?
        @objc func tick(_ link: CADisplayLink) { owner?.tick(link) }
    }

    let layer = CAMetalLayer()
    private let copier: MetalPixelCopier
    private let queue: MTLCommandQueue
    private let target = TickTarget()
    private let retainMapping: (UInt32) -> (() -> Void)
    private var mappings: [Int: (BufferSet.Entry, MTLBuffer)] = [:]
    private var displayLink: CADisplayLink?
    private var pending: Frame?
    private var inFlight = 0
    private var suspended = false
    private(set) var failed = false
    var onPresented: (() -> Void)?
    var onFailure: (() -> Void)?
    private(set) var rate = ScreenRate()
    var onRate: (() -> Void)?
    /// Whether the display link runs. It must not while nothing is drawn.
    var ticking: Bool { displayLink.map { !$0.isPaused } ?? false }

    init?(parent: CALayer, retainMapping: @escaping (UInt32) -> (() -> Void)) {
        guard let device = MTLCreateSystemDefaultDevice(),
              let copier = MetalPixelCopier(device: device),
              let queue = device.makeCommandQueue() else { return nil }
        self.copier = copier
        self.queue = queue
        self.retainMapping = retainMapping
        layer.device = device
        layer.pixelFormat = .bgra8Unorm
        layer.colorspace = CGColorSpaceCreateDeviceRGB()
        layer.framebufferOnly = false // the trusted compute kernel writes pixels
        layer.maximumDrawableCount = 3
        layer.allowsNextDrawableTimeout = true
        // Steady frames need no layer-property changes. Visibility transitions
        // below use a transaction to keep privacy clearing atomic with pixels.
        layer.presentsWithTransaction = false
        layer.isOpaque = false
        layer.isHidden = true
        parent.addSublayer(layer)
        target.owner = self
        let link = CADisplayLink(target: target, selector: #selector(TickTarget.tick(_:)))
        let hz = Float(UIScreen.main.maximumFramesPerSecond)
        link.preferredFrameRateRange = CAFrameRateRange(minimum: min(30, hz), maximum: hz, preferred: hz)
        link.isPaused = true
        link.add(to: .main, forMode: .common)
        displayLink = link
    }

    deinit { displayLink?.invalidate() }

    func resize(bounds: CGRect, width: Int, height: Int, scale: CGFloat) {
        if layer.drawableSize != CGSize(width: width, height: height) {
            pending = nil
        }
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        layer.frame = bounds
        layer.contentsScale = scale
        layer.drawableSize = CGSize(width: width, height: height)
        CATransaction.commit()
    }

    /// release must be idempotent and safe on any thread.
    func enqueue(_ set: BufferSet, buf: Int, release: @escaping () -> Void) -> Bool {
        guard !failed, !suspended else { return false }
        guard set.entries.indices.contains(buf) else { fail(); return false }
        let entry = set.entries[buf]
        let page = UInt64(getpagesize())
        guard entry.addr % page == 0, entry.size % page == 0,
              entry.size <= UInt64(copier.device.maxBufferLength),
              let ptr = UnsafeMutableRawPointer(bitPattern: UInt(entry.addr)) else {
            fail()
            return false
        }
        let buffer: MTLBuffer
        if let cached = mappings[buf], cached.0 == entry {
            buffer = cached.1
        } else {
            let releaseMapping = retainMapping(set.gen)
            guard let imported = copier.device.makeBuffer(bytesNoCopy: ptr, length: Int(entry.size),
                                                           options: .storageModeShared,
                                                           deallocator: { _, _ in releaseMapping() }) else {
                releaseMapping()
                fail()
                return false
            }
            buffer = imported
            mappings[buf] = (entry, buffer)
        }
        // Replacing a pending frame releases its buffer immediately. Never
        // accumulate a queue of frames that the display can no longer show.
        pending = Frame(buffer: buffer, set: set, release: release)
        displayLink?.isPaused = false
        return true
    }

    func pause(clear: Bool) {
        suspended = true
        pending = nil
        mappings.removeAll() // unpin idle mappings once in-flight GPU work ends
        displayLink?.isPaused = true
        if clear {
            CATransaction.begin()
            CATransaction.setDisableActions(true)
            layer.isHidden = true
            CATransaction.commit()
            CATransaction.flush()
        }
    }

    func resume() { suspended = false }

    func discardPending() { pending = nil; displayLink?.isPaused = true }

    func replaceBuffers() {
        discardPending()
        mappings.removeAll()
    }

    func close() {
        pause(clear: true)
        displayLink?.invalidate()
        displayLink = nil
        layer.removeFromSuperlayer()
    }

    private func tick(_ link: CADisplayLink) {
        if rate.tick(interval: link.targetTimestamp - link.timestamp) { onRate?() }
        draw()
    }

    private func draw() {
        guard !suspended, !failed, inFlight < 2, let frame = pending else {
            if pending == nil { displayLink?.isPaused = true }
            return
        }
        autoreleasepool {
            guard layer.drawableSize == CGSize(width: frame.width, height: frame.height),
                  let drawable = layer.nextDrawable(),
                  let commands = queue.makeCommandBuffer(),
                  copier.encode(buffer: frame.buffer, width: frame.width, height: frame.height,
                                stride: frame.stride, texture: drawable.texture, commands: commands) else {
                fail()
                return
            }
            pending = nil
            inFlight += 1
            commands.addCompletedHandler { [weak self, frame] command in
                // This capture keeps the slot leased through the GPU read.
                // Cached imports separately keep its generation mapped.
                withExtendedLifetime(frame) {}
                let error = command.status == .error
                DispatchQueue.main.async {
                    guard let self = self else { return }
                    self.inFlight -= 1
                    if error { self.fail() }
                }
            }
            if layer.isHidden || layer.superlayer?.contents != nil {
                // A privacy curtain/initial fallback image must disappear in
                // the same transaction that installs the new Metal image.
                layer.presentsWithTransaction = true
                commands.commit()
                commands.waitUntilScheduled()
                CATransaction.begin()
                CATransaction.setDisableActions(true)
                layer.isHidden = false
                layer.superlayer?.contents = nil
                drawable.present()
                CATransaction.commit()
                CATransaction.flush()
            } else {
                layer.presentsWithTransaction = false
                commands.present(drawable)
                commands.commit()
            }
            onPresented?()
        }
    }

    private func fail() {
        failed = true
        pause(clear: true)
        onFailure?()
    }
}
#endif
#endif
