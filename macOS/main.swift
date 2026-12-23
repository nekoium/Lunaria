import AppKit

MainActor.assumeIsolated {
    let app = NSApplication.shared
    if CommandLine.arguments.dropFirst().first == "--smoke-restore" {
        app.setActivationPolicy(.prohibited)
        do {
            try verifyRestart()
            exit(0)
        } catch {
            fputs("Restart verification failed\n", stderr)
            exit(1)
        }
    }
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
    #if ISOLATED_DEMO
    let root = Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent("Demo Board", isDirectory: true)
    #else
    let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
    let root = support.appendingPathComponent("Lunaria", isDirectory: true)
    #endif
    let controller = Controller(store: Store(root: root))
    app.setActivationPolicy(.accessory)
    app.delegate = controller
    withExtendedLifetime(controller) { app.run() }
}
