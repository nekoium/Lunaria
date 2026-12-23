# Contributing

Build on Windows with Go 1.26.4 or later. The prototype uses Windows system DLLs for its interface and rendering. BMP, TIFF, and WebP decoding use `golang.org/x/image`. AVIF decoding uses a bundled decoder through a Go WebAssembly runtime; users do not need to install an image codec.

```powershell
go test ./...
go vet ./...
go build -ldflags "-H windowsgui -s -w" -o Lunaria.exe .
```

`TestIssue8Measure` checks the performance goals in `docs/PRD-performance.md`. Download the issue #4 photo as described in `docs/superpowers/plans/2026-11-23-performance.md`; its GitHub attachment is only a screenshot. With the AVIF at `.tmp/issue-8/issue4.avif`, run `$env:LUNARIA_MEASURE='1'; go test -run '^TestIssue8Measure$' -v -timeout 20m .`. The test measures its own total process working set, not Task Manager's active private working set or the built app. Large AVIF currently exceeds one second, so this optional measurement intentionally reports failure. Keep that gap visible. Run `go test -run '^TestIssue8ImportResponsiveness$' -v -timeout 1m .` with the same environment to check dragging during AVIF loading. Remove `LUNARIA_MEASURE` afterward. See `docs/PERFORMANCE.md` for results and limitations.

Normal imports run one at a time off the UI thread. Queue and completion handling stay on the UI thread; workers never mutate board state. Copy/cut uses a separate worker pinned to a Windows thread on the initiating desktop, retains a delete-shareable original handle or immutable pixel buffer, and prepares and publishes fully rendered PNG and DIBV5 data there. One active request and one replaceable pending request bound work; generation checks discard superseded results. The UI timer removes the exact cut image only after successful publication, without changing visibility or deleting a newly selected image. Shutdown cancels outstanding requests. PNG sources are detected by their signature and published byte-for-byte; they are decoded only for DIBV5. Other images use PNG's fast encoder. DIBV5 converts NRGBA/RGBA row slices directly, including straight-alpha conversion for RGBA. Copy and cut publish PNG and DIBV5 only, excluding CF_HDROP so receiving apps treat the clipboard contents as an image. All formats use Windows-owned global memory, preserving image clipboard data after shutdown.

Clipboard integration tests use a private window station and skip explicitly if Windows denies that station clipboard access; every subtest binds its own OS thread and native owner to that station. Async tests exercise real decoding/encoding with an in-memory clipboard sink, including paused decoding, immediate hiding, deletion during copying, latest-request coalescing, exact cut targets, persistence, failure preservation, and cancellation. PNG pass-through, CF_HDROP exclusion on copy and cut, source deletion, non-PNG fallback, direct DIB pixel equivalence, and a 1080p preparation-time check cover the fast path. `go test -run '^$' -bench '^BenchmarkClipboardDIB$' .` measures DIB conversion independently. Queue tests use hidden native windows. Copy/cut failures preserve the selected image and report through the diagnostic log without a modal prompt. For built-app measurements, use temporary `LOCALAPPDATA` and launch any background PowerShell with `Start-Process powershell -WindowStyle Hidden` to avoid opening a console on the user's desktop.

HEIC/HEIF decoding uses `github.com/gen2brain/h265/heic`, with automatic container transforms, a 40-million-pixel coded-frame limit, and at most four decoding workers. It selects the primary image or first sequence frame. RGB output retains the source color space; no additional ICC conversion or HDR tone mapping is applied. Runtime files do not require Windows HEIF/HEVC extensions.

Include `THIRD_PARTY_NOTICES.txt` with binary distributions. Animated WebP import extracts and composites the first frame using the existing WebP decoder; it does not decode the remaining frames.

For native API smoke checks, quit any running instance and run from this folder:

```powershell
Start-Process .\Lunaria.exe -ArgumentList '--smoke-test', 'testdata/sample.png' -Wait
Get-Content .\smoke-result.json
```

These checks exercise window styles, geometry, edit operations, synthetic Shell drop payloads, and surface recreation. Smoke mode does not request keyboard focus and does not read or write the user's saved board. They are not proof of usable desktop behavior.

Board persistence tests use isolated temporary storage and cover restart restoration, source removal, deletion, completed drags, invalid metadata, failed atomic replacement, and smoke isolation. For manual restart testing, add images, move/resize/rotate them, quit through the tray, and relaunch; confirm image order and transforms persist even after moving the original files. Do not delete or edit the user's existing `%LOCALAPPDATA%\Lunaria` folder for testing.

The checked-in `lunaria_windows_amd64.syso` embeds the Windows compatibility manifest needed for layered child windows and the application icon. The approved seedless B1 overlapping-pods artwork is `assets/lunaria.png`. After editing the manifest or source artwork, run `go generate ./...` to regenerate `assets/lunaria.ico` and the Windows resources. The icon includes 16, 20, 24, 32, 40, 48, 64, 128, and 256 px sizes; the tray loads the matching small system icon size from those same resources. Generation downloads the pinned resource compiler as a build tool, not an application dependency.

Actual computer-use tests must verify the exposed desktop with a non-maximized Explorer window: invoke editing, drop a file, move, resize, rotate, remove, switch back to Explorer without closing editing, maximize Explorer to finish editing, and confirm that passive images remain visible. Inspect screenshots after actions; successful input delivery alone is not a pass.

Rendering uses Windows GDI+ with layered windows. A transparent image-layer cache reuses the composed board across edit entry/exit, fades, and handle redraws; image identity, order, transforms, and screen dimensions invalidate it. The cache owns Go pixels rather than persistent native handles, and is released when the board becomes empty. It costs four bytes per screen pixel (about 15.6 MiB at 2560 × 1600). `TestEditEntryReusesImageScene` measures a 20-image board on a private desktop without taking the user's focus, and `TestImageSceneInvalidation` compares cached pixels against direct GDI+ rendering while exercising invalidation. Desktop display and editing use separate native windows. In desktop placement, the editor remains below ordinary windows and the taskbar, takes focus on invocation unless a drag is active, and exits when a maximized application becomes foreground. Floating placement reuses the top-level editor with native topmost ordering; normal mode adds click-through and no-activation styles and removes the editing background and controls. Both shortcuts toggle independent settings. `floating_windows_test.go` exercises native window styles, foreground preservation, selection/content preservation, fade reversal, return to desktop, and Explorer/display recovery without starting another Lunaria instance or accessing saved board data. It also checks immediate desktop auto-exit behind a maximized app, including when the editor or tray has focus, and preserves editing for non-maximized, hidden, and minimized apps. Foreground lookup is substituted during these regression checks so tests do not activate the user's applications. These API checks do not establish visual ordering over actual fullscreen applications or real mouse interaction. Manually verify all four states, clicks through images into another app, top editing over a maximized app, and both shortcuts while fullscreen. On raised Explorer desktops (`Progman` has `WS_EX_NOREDIRECTIONBITMAP`), the passive board is parented to `Progman` between `SHELLDLL_DefView` and the wallpaper `WorkerW`. It uses `SetLayeredWindowAttributes` with GDI painting; per-pixel `UpdateLayeredWindow` content was invisible in this arrangement. The separate top-level editor retains per-pixel alpha. The smoke test checks parentage, sibling order, and the passive layered mode.

Do not accept a parent/style check or `PrintWindow` capture alone as visual proof. A short non-activating DWM thumbnail of `Progman` showed the passive fixture overlapping the Recycle Bin, with the icon and label above it and wallpaper behind it. A prior icon-view-parent experiment showed the image covering the icon despite correct sibling order; that path was rejected. Desktop captures and native smoke results remain local under `docs/verification/` and are excluded from Git. This compositor check does not establish real mouse interaction or Explorer restart recovery.

Keep visible checks brief and announced. Do not minimize or rearrange the user's applications merely to capture the desktop. Treat interference or occlusion as inconclusive, not a product failure or a pass. The passive color-key path flattens partial alpha against a near-black key and treats exact #010203 as transparent; it needs an alpha-capable composition path for fidelity-sensitive transparent images.

`visibility_windows_test.go` reuses the floating-mode native fixture to verify the checked **Hide Lunaria** menu item, disabled controls, both placements, immediate edit/drag/fade cleanup, hidden shortcut behavior, display and destroyed-surface recovery, pending imports, and board preservation. These checks do not use the user's saved board or request focus. Manually check the tray item, hide while editing and floating, then uncheck it and confirm the previous placement returns without editing. No hide shortcut is registered, and hiding resets on launch.

Startup registration tests use an isolated per-process registry key, never the user's Run or StartupApproved entries. They check quoted executable paths, registration updates and removal, preservation of other values, Windows-disabled records, and menu labels. For a manual check, enable **Start at login** through the tray, reopen the menu, restart Lunaria, and confirm the check mark persists. Disable it afterward if it was previously off. A real sign-out/sign-in check is needed to establish launch behavior under the user's Windows startup controls.

## macOS

Use `bash macOS/build.sh --test` on a Mac with Xcode. This builds a native AppKit app for the host architecture and runs the packaged executable with `--smoke-test`. Build outputs, Swift modules and temporary fixtures are local to `.tmp/macOS/`. The smoke path uses a hidden NSPanel, synthesized images and v1 metadata, and private, uniquely named NSPasteboards. It dispatches local Carbon events, calls the drag destination with an NSDraggingInfo fixture, sends constructed NSEvents through panel and view handlers, and launches a second process to verify restoration. It never claims global shortcuts, orders the panel on screen, changes login items, or opens the real board. The Windows binary and its packaging remain separate.

For manual checks, `bash macOS/build.sh --demo --test` builds `.tmp/macOS/demo/Lunaria.app` with a separate bundle ID. Keep it in a writable directory. This variant stores its board and downloads in `Demo Board` beside the app, uses a private clipboard for internal round trips, and omits login registration. If the shortcuts are occupied, use the menu bar icon instead. Quit from the menu before moving the folder. Only the standard build can test real clipboard interoperability and login registration.

Offscreen checks cannot establish actual Finder icon order, click-through, Spaces, hotkey conflicts, drag delivery, focus restoration, login launch or clipboard interoperability. With permission on a dedicated test account, manually verify the four placement/edit combinations over Finder and a maximized app, switching Spaces, hide/show, file drop and clipboard round trips, and Start at login after a login cycle. Do not capture a personal desktop or use a real board in test evidence.

## Release a portable package

Run the normal tests and vet checks above, then package on Windows x64:

```powershell
.\tools\Package.ps1 -Version 0.1.0
```

The script builds with `-trimpath` to omit local source paths, then writes a versioned ZIP and SHA-256 file under `.tmp/release-<version>/`. Use a fresh staging folder for each build. The ZIP includes the README, its image assets, license, and third-party notices.

Before publishing, scan tracked files and Git history for secrets, verify package contents, and update `bucket/lunaria.json` with the version, permanent release URL, and ZIP hash. Record user-facing notes under `docs/releases/`. Commit and push, tag that commit with the version (for example, `0.1.0`), and publish the ZIP and checksum as GitHub release assets. Do not replace published ZIPs; Scoop relies on their hashes. Download the published ZIP to verify its checksum, then run `gh workflow run sync.yml --repo nekoium/scoop-bucket`. Confirm the shared bucket's **Sync manifests** workflow succeeds and contains the released version before checking installation through `nekoium/lunaria` and announcing Scoop availability.

Keep `bucket/lunaria.json` as the source manifest. Existing installations using the original `lunaria` bucket continue to update without migration. The shared [nekoium bucket](https://github.com/nekoium/scoop-bucket) copies this manifest hourly and on manual workflow runs, verifying changed release downloads against their SHA-256 before publishing. Do not edit the shared copy directly.

Scoop's `checkver` and `autoupdate` fields support maintainer updates; this repository does not update the source manifest automatically. Board data remains outside the installation directory and must not be removed during upgrades or uninstalls.

`docs/DESIGN.md` records product decisions only. Keep implementation notes out of it.
