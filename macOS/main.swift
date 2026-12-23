import AppKit

MainActor.assumeIsolated {
    let app = NSApplication.shared
    if CommandLine.arguments.dropFirst().first == "--smoke-test" {
        app.setActivationPolicy(.prohibited)
        do {
            try smokeTest()
            exit(0)
        } catch {
            fputs("Smoke failed: \(error.localizedDescription)\n", stderr)
            exit(1)
        }
    }
    let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
    let controller = Controller(store: Store(root: support.appendingPathComponent("Lunaria", isDirectory: true)))
    app.setActivationPolicy(.accessory)
    app.delegate = controller
    withExtendedLifetime(controller) { app.run() }
}
