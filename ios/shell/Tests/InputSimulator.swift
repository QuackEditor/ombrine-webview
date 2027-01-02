import UIKit

@MainActor private final class InputObserver: NSObject, UITextInputDelegate {
    var events: [String] = []
    #if compiler(>=6.1)
    @available(iOS 18.4, *)
    func conversationContext(_ context: UIConversationContext?, didChange textInput: UITextInput?) {}
    #endif
    var selectionChanges = 0
    func selectionWillChange(_ textInput: UITextInput?) { selectionChanges += 1 }
    func selectionDidChange(_ textInput: UITextInput?) {}
    func textWillChange(_ textInput: UITextInput?) {
        events.append(textInput?.markedTextRange == nil ? "empty" : "marked")
    }
    func textDidChange(_ textInput: UITextInput?) {
        events.append(textInput?.markedTextRange == nil ? "committed" : "pending")
    }
}

// Run in a simulator process without starting the browser. The view still
// has to answer UIKit synchronously before any Go round trip.
@main
struct InputSimulator {
    @MainActor static func wait(_ what: String, _ ok: () -> Bool) {
        let end = Date(timeIntervalSinceNow: 10)
        while !ok() {
            precondition(Date() < end, "never came: \(what)")
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.01))
        }
    }

    // The browser is told the rate the display link runs at, 0 before that.
    @MainActor static func refreshRate(_ controller: BrowserViewController) {
        let shell = Shell.shared
        shell.viewController = controller // as SceneDelegate does
        shell.startIfNeeded(scale: 2) // with the stub in place of the browser
        var sent: Int { Int(shell.lastConfig!.suffix(4).reduce(UInt32(0)) { $0 << 8 | UInt32($1) }) }
        precondition(shell.lastConfig?.count == 56 && sent == 0, "a rate before any was measured")
        for _ in 0..<600 where sent == 0 {
            let n = shell.presenter.framesPresented
            shell.didBecomeActive() // the stub answers with a frame
            wait("a frame") { shell.presenter.framesPresented > n }
        }
        precondition(sent == shell.presenter.refreshMilliHz && (30_000...240_000).contains(sent), "sent \(sent)")
        print("refresh rate sent: \(sent)")
    }

    // The display link runs for frames only, not while the page stands still.
    @MainActor static func standstill(_ window: UIWindow) {
        let (w, h) = (64, 64)
        let size = max(w * h * 4, Int(getpagesize()))
        let p = mmap(nil, size, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0)!
        precondition(p != MAP_FAILED)
        let set = BufferSet(width: w, height: h, stride: w * 4, gen: 1,
                            entries: [BufferSet.Entry(addr: UInt64(UInt(bitPattern: p)), size: UInt64(size))])
        guard let metal = MetalPresenter(parent: window.layer, retainMapping: { _ in {} }) else {
            preconditionFailure("no Metal: nothing was tested")
        }
        defer { metal.close() }
        metal.resize(bounds: CGRect(x: 0, y: 0, width: w, height: h), width: w, height: h, scale: 1)
        var drawn = 0
        metal.onPresented = { drawn += 1 }
        precondition(!metal.ticking, "it runs before the first frame")
        for i in 1...3 {
            precondition(metal.enqueue(set, buf: 0, release: {}) && metal.ticking, "it does not run for a frame")
            wait("frame \(i)") { drawn == i }
            wait("the pause after frame \(i)") { !metal.ticking }
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.1))
            precondition(!metal.ticking && drawn == i, "it goes on without a frame")
        }
    }

    @MainActor static func main() {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 393, height: 852))
        let controller = BrowserViewController(shell: .shared)
        window.rootViewController = controller
        window.makeKeyAndVisible()
        let commands = controller.keyCommands ?? []
        precondition(commands.count == 5)
        for key in ["l", "t", "w", "r", "f"] {
            precondition(commands.contains { $0.input == key && $0.modifierFlags == .command })
        }
        let view = controller.browserView
        let traits: UITextInputTraits = view
        var state = TextState()
        state.flags = TextState.flagHasText
        for kind in [TextState.kindURL, TextState.kindEmail, TextState.kindPassword] {
            state.kind = kind
            view.applyTextState(state)
            precondition(traits.isSecureTextEntry == (kind == TextState.kindPassword))
            // The type for one-time codes keeps the Passwords button away.
            precondition((traits.textContentType ?? nil) == (kind == TextState.kindPassword ? .oneTimeCode : nil))
            precondition(traits.autocorrectionType == .no && traits.spellCheckingType == .no)
            precondition(traits.smartQuotesType == .no && traits.smartDashesType == .no)
        }
        // Address bar (search layout + Go): space key, Go return key, no correction.
        state.kind = TextState.kindSearch
        state.action = TextState.actionGo
        view.applyTextState(state)
        precondition(traits.keyboardType == .webSearch && traits.returnKeyType == .go)
        precondition(traits.autocorrectionType == .no && traits.spellCheckingType == .no)
        // Signed number field vs unsigned decimal pad.
        state.kind = TextState.kindDecimal
        state.action = TextState.actionDefault
        state.flags = TextState.flagHasText | TextState.flagSigned
        view.applyTextState(state)
        precondition(traits.keyboardType == .numbersAndPunctuation)
        state.flags = TextState.flagHasText
        view.applyTextState(state)
        precondition(traits.keyboardType == .decimalPad)
        // Command-L, T and F must activate first responder without a touch tap.
        for (cmd, action) in [("l", TextState.actionGo), ("t", TextState.actionGo), ("f", TextState.actionSearch)] {
            view.applyTextState(TextState())
            precondition(!view.isFirstResponder)
            view.browserCommand(cmd)
            var focus = TextState()
            focus.kind = TextState.kindSearch
            focus.action = action
            focus.flags = TextState.flagHasText
            view.applyTextState(focus)
            precondition(view.isFirstResponder)
        }
        state.kind = TextState.kindText
        state.action = TextState.actionDefault
        state.flags = TextState.flagHasText
        view.applyTextState(state)
        precondition(traits.autocorrectionType == .yes && traits.isSecureTextEntry == false)
        precondition((traits.textContentType ?? nil) == nil)
        view.setMarkedText("にほん", selectedRange: NSRange(location: 0, length: 2))
        precondition(view.selectedTextRange.flatMap { view.text(in: $0) } == "にほ")
        view.selectedTextRange = BrowserTextRange(start: 1, end: 2)
        view.deleteBackward()
        precondition(view.markedTextRange.flatMap { view.text(in: $0) } == "にん")
        view.insertText("人")
        view.setMarkedText("ni", selectedRange: NSRange(location: 2, length: 0))
        view.setMarkedText(nil, selectedRange: NSRange(location: 0, length: 0))
        view.setMarkedText("한", selectedRange: NSRange(location: 1, length: 0))
        view.unmarkText()
        let range = view.textRange(from: view.beginningOfDocument, to: view.endOfDocument)
        precondition(view.markedTextRange == nil && range.flatMap { view.text(in: $0) } == "人한")
        refreshRate(controller)
        standstill(window)
        let observer = InputObserver()
        view.inputDelegate = observer
        view.setMarkedText("字", selectedRange: NSRange(location: 1, length: 0))
        view.browserCommand("w")
        precondition(observer.events == ["marked", "committed"])
        observer.events = []
        view.setMarkedText("字", selectedRange: NSRange(location: 1, length: 0))
        view.unmarkText()
        precondition(observer.events.isEmpty)
        state.text = "café"
        state.selStart = 4
        state.selEnd = 4
        view.applyTextState(state)
        observer.events = []
        observer.selectionChanges = 0
        let first = view.caretRect(for: view.endOfDocument)
        for offset in 1...120 {
            state.y0 = -offset
            state.y1 = 36 - offset
            view.applyTextState(state)
        }
        precondition(view.caretRect(for: view.endOfDocument).minY < first.minY)
        precondition(observer.events.isEmpty && observer.selectionChanges == 0)
        state.selStart = 0
        state.y0 -= 1
        view.applyTextState(state)
        precondition(observer.selectionChanges == 1)
        precondition(view.selectedTextRange.flatMap { view.text(in: $0) } == "café")
        observer.events = []
        state.y0 -= 1
        state.text = "cafe"
        view.applyTextState(state)
        precondition(observer.events.count == 2)
        view.insertText("x")
        state.y0 -= 1
        view.applyTextState(state)
        let full = view.textRange(from: view.beginningOfDocument, to: view.endOfDocument)
        precondition(full.flatMap { view.text(in: $0) } == "cafe")
        print("InputSimulator passed")
    }
}
