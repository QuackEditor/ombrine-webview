# Android presentation latency

`android/shell/src/org/ombrine/browser/Presenter.java` copies Go's shared
RGBA frame into an `ImageWriter` image, then queues it to a `SurfaceView`.
The socket reader calls `draw` synchronously and acknowledges the Go
buffer after the copy and queue complete. There is only one dequeued
image at a time; the parallel copy workers share that image.

Keep `ImageWriter`'s `maxImages` at **1**. This does not put Android's
consumer into single-buffer mode: the native queue also reserves the
consumer's minimum number of undequeued buffers. Increasing `maxImages`
enlarges the native queue and lets old frames accumulate during continuous
scrolling. See the [ImageWriter API](https://developer.android.com/reference/android/media/ImageWriter)
and [AOSP's native queue allocation](https://android.googlesource.com/platform/frameworks/base/+/refs/heads/main/media/jni/android_media_ImageWriter.cpp#534).

## Pixel 10a investigation, 29 December 2026

Device: Android 17 / API 37, 1080 x 2424, active refresh rate 60 Hz.
The fixture was a local static page with 240 synthetic comments, plain
text and no scripts or external resources. After loading and checking
the page, each measured run used six upward `adb input swipe` gestures from (700,1900) to
(700,650), lasting 1000 ms each. Display settings were left unchanged.

`dumpsys SurfaceFlinger --latency` supplied presentation timestamps for
the active Ombrine SurfaceView layer. The ring was cleared before each
run and sampled after each swipe, deduplicating records. Intervals over
100 ms between gestures were excluded from cadence statistics.

| Path | Median buffer age | 95th percentile frame interval |
| --- | ---: | ---: |
| ImageWriter, maxImages 3, first run | 72.51 ms | 16.72 ms |
| ImageWriter, maxImages 1, first run | 46.54 ms | 16.73 ms |
| ImageWriter, maxImages 1, repeat | 46.70 ms | 16.77 ms |
| ImageWriter, maxImages 3, repeat | 72.60 ms | 16.72 ms |

Here buffer age means actual-present minus desired-present timestamp.
For this unchanged ImageWriter path, reducing the allowance saved about
26 ms while preserving 60 Hz cadence. This is not a measurement of total
finger-to-display latency. CPU use did not improve consistently.

Chrome on the same fixture also maintained 60 Hz. Its corresponding
timestamp difference was about 25 ms, but its desired-present timestamp
policy can differ, so that number is only a comparison point.

A synchronous OpenGL ES 3 texture-upload prototype reduced aggregate
process CPU time in one run (10.87 to 8.78 CPU seconds), but left logged
input-to-frame timing around 47 ms and introduced occasional 33 ms frame
intervals. It was not retained. The iOS Metal change addresses a separate
CGImage copy-on-write problem that does not apply to ImageWriter.

When changing this path, repeat the physical-device cadence test and
check surface recreation through rotation, keyboard resizing and
background/resume. Preserve premultiplied RGBA transparency for hardware
video layers and the existing private-window capture protections.
