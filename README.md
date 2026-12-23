# <img src="assets/lunaria.png" width="40" height="40" align="top" alt=""> Lunaria

### Your loved images, always with you.

A reference image, a place you want to visit, a little reminder of what you're working toward. Put it on your desktop instead of leaving it in a folder.

Lunaria is a small native desktop vision board for Windows and [macOS](#macos-source-build). Drop in images, arrange them above your wallpaper, and get back to work. Your desktop icons still work. Float the board above another app to keep references beside your work.

Press **Ctrl+Alt+L** to arrange your images. Press it again to let clicks pass through. Your board saves automatically and comes back when you next open Lunaria.

## See it in use

**On your desktop**

![Lunaria desktop board with lake and forest photos freely arranged at different sizes and angles](assets/readme/desktop-board.png)

**Above your work**

![Lunaria references floating above a notes window, with corner resize handles and a rotation handle on the selected image](assets/readme/floating-references.png)

## Get started

**Windows x64 · Portable · No additional application runtime required**

Download [Lunaria 0.1.4](https://github.com/nekoium/Lunaria/releases/tag/0.1.4), extract the ZIP, and run `Lunaria/Lunaria.exe`. Quit any older instance through its notification-area menu before replacing it. The executable is unsigned.

Lunaria stays in the notification area. If Windows hides its icon, look under the overflow arrow. Click the icon to toggle editing, or right-click for image import, board placement, **Hide Lunaria**, **Start at login**, and Quit.

### Install with Scoop

With [Scoop](https://scoop.sh) installed:

```powershell
scoop bucket add nekoium https://github.com/nekoium/scoop-bucket
scoop install nekoium/lunaria
```

It adds a Start menu shortcut and a `lunaria` command. Quit Lunaria before updating with `scoop update lunaria`. Updating or uninstalling leaves your saved board in `%LOCALAPPDATA%\Lunaria`.

### Build from source

Install Go 1.26.4 or later, then run from this folder on Windows:

```powershell
go build -trimpath -ldflags "-H windowsgui -s -w" -o Lunaria.exe .
.\Lunaria.exe
```

### macOS source build

On macOS 13 or later with Xcode installed, run `bash macOS/build.sh`, then open `.tmp/macOS/Lunaria.app`. This is a local, ad-hoc signed build, not a notarized release. Move the app to a stable location before enabling **Start at login**; macOS may require approval in System Settings.

Click the menu bar icon or press **Control+Option+L** to edit. **Control+Option+Shift+L** toggles floating. Right-click or Control-click the icon for the menu. Use **Command+V/C/X** for paste/copy/cut. Click outside the images to deselect, and press Escape to finish. The board uses the primary screen. Desktop coverage detection uses the front app's visible window bounds, not its zoom state; full-screen Spaces, Stage Manager and other floating windows can affect placement.

The Mac app uses Image I/O, so format support depends on macOS. Images remain local under `~/Library/Application Support/Lunaria/`. To move a board between platforms, quit both apps, back up both folders, and copy `board.json` and `images` together to an empty destination. Coordinates are preserved numerically (Mac points, Windows pixels); different screen sizes can put images off-screen. There is no automatic sync.

The remaining instructions describe Windows.

## Make it your board

Press **Ctrl+Alt+L** to enter edit mode. Drop image files onto the board, press **Ctrl+V** to paste copied files or clipboard images, or choose **Add Image…** from the tray menu.

Click an image to select it and bring it to the front. Drag its body to move it, a corner to resize it, or the handle above it to rotate it. Rotation snaps near quarter turns. Press **Ctrl+C** to copy the selected image, **Ctrl+X** to cut it, or **Delete** to remove it. Copy and cut put the full-resolution image on the clipboard, preserving transparency; board size and rotation do not change the copied image. PNG sources keep their original bytes. Copy and cut publish image formats only, so image-aware apps receive image data. Preparation runs in the background, so you can keep editing or hide the board. Cut removes its image after the clipboard is ready; repeated shortcuts keep the latest request. Paste it into Lunaria or another image-aware app with **Ctrl+V** once copying finishes.

PNG, JPEG, GIF, WebP, AVIF, HEIC, HEIF, BMP, and TIFF are supported. Animated or multipage images show their first frame or page; HEIC uses the primary image or first sequence frame. Lunaria reads the file contents, so an AVIF downloaded with a `.jpg` name still opens. No Windows image codec installation is needed.

In edit mode, right-click an image and choose **Download** to get the original back. Lunaria saves the unchanged file in your Downloads folder without replacing existing files.

### Keep references above your work

Press **Ctrl+Alt+Shift+L**, or choose **Float above apps** from the tray menu. The same shortcut or **Return to desktop** puts the board back behind your applications. Placement and editing are independent: you can float images without taking focus away from your current app.

Outside edit mode, clicks pass through images to the desktop or application underneath. In desktop placement, images sit below desktop icons and ordinary application windows. Floating uses Windows' standard always-on-top behavior; exclusive fullscreen apps, secure desktops, and other topmost windows may still cover it.

### Take a break from your board

Right-click the tray icon and check **Hide Lunaria** to hide all images and end editing. Uncheck it to show the board again in its previous desktop or floating placement, outside edit mode. Your images and arrangement stay intact.

While hidden, image import, editing, and placement controls are disabled. The existing shortcuts and tray left-click leave the board hidden. The tray icon and Quit remain available. Hiding lasts until you uncheck it or restart Lunaria; there is no hide shortcut.

### Start at login

Automatic startup is **off by default**. Right-click the tray icon and select **Start at login** to enable it. A check mark means the startup entry exists; select it again to remove the entry. Login restores your saved board in desktop normal mode without opening the editor.

If Windows has disabled the entry, the checked item reads **Start at login (Disabled in Windows)**. Re-enable Lunaria in **Task Manager → Startup apps**, or select the tray item to remove the registration. Lunaria respects Windows' disabled state. If the registration cannot be read, the item shows **Start at login (state unavailable)** and Lunaria reports the error after the menu closes. Failed changes are also reported.

This creates only a per-user `Lunaria` value under `HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run`; no administrator rights are required. The entry points to the executable's current location. Disable it before moving or removing a portable copy, then run the new copy and enable it again. Removing saved board data does not remove startup registration. Windows startup controls or organizational policy may still prevent launch.

### Controls

| Action | Control |
| --- | --- |
| Start or finish editing | **Ctrl+Alt+L**, or click the tray icon |
| Switch desktop / floating placement | **Ctrl+Alt+Shift+L**, or the tray menu |
| Hide or show the board | Check or uncheck tray menu **Hide Lunaria** |
| Add images | Drop files in edit mode, or tray menu **Add Image…** |
| Paste images | **Ctrl+V** in edit mode |
| Copy the selected image | **Ctrl+C** in edit mode |
| Cut the selected image | **Ctrl+X** in edit mode |
| Select and bring an image to the front | Left-click the image |
| Move / resize / rotate | Drag the body / a corner / the handle above the image |
| Remove the selected image | **Delete** |
| Save an original to Downloads | Right-click an image in edit mode, then **Download** |
| Finish editing | **Escape**, **Ctrl+Tab**, or **Ctrl+Alt+L** |
| Quit | Right-click the tray icon, then **Quit** |

In desktop placement, activating a maximized app also ends editing. Non-maximized apps leave it open. Floating edit mode stays open when you switch apps. Returning to desktop behind a maximized app ends editing. Leaving floating edit mode returns focus to the previous app if it is still open and Lunaria still has focus. During an active file drag, the editor waits until the drop completes before taking keyboard focus. Lunaria starts in desktop normal mode.

## Your board stays yours

Images stay local. Lunaria does not upload them or connect to a service.

Your board lives in `%LOCALAPPDATA%\Lunaria\board.json`, with managed copies in the adjacent `images` folder. Moving or deleting the original files does not break it. Order, positions, sizes, and rotations save after imports, deletions, and completed edits, then restore on launch.

Keep the JSON and image folder together when backing up your board. Copies use additional disk space; deleting an image from the board removes its copy after a successful save. Removing the portable app does not remove your board.

Saves replace the JSON atomically. If a save fails, Lunaria reports the error and keeps the current session in memory; the previous saved board remains intact. An unreadable board or missing or damaged stored image prevents startup rather than silently replacing saved data.

## Current limits

Lunaria currently supports the primary monitor only. There is no settings window, configurable shortcuts, or undo/redo history. A cut image remains on the clipboard for pasting. Both global shortcuts must be available; Lunaria reports registration conflicts. Images larger than 40 megapixels are rejected.

Lunaria keeps smaller display copies in memory, capped to a 1080p screen budget. Enlarging an image can make it softer; **Download** preserves the original. Images load one at a time in the background so you can keep editing. Large AVIF files can still take several seconds, with a notification for slow imports. Temporary memory use can rise during decoding.

HEIC/HEIF import uses a bundled decoder and applies container rotation. HEIF files using other codecs may be unsupported. Colors remain in the source color space; ICC profiles and HDR are not converted for display.

On newer Windows desktop layouts, partially transparent image areas can appear darker in desktop normal mode, and exact `#010203` pixels are treated as transparent. Floating placement and edit mode preserve per-pixel transparency. Desktop attachment depends on Explorer; if no suitable desktop host is available, the board stays hidden rather than moving above icons.

## Feedback

[Report a problem or suggest an improvement](https://github.com/nekoium/Lunaria/issues). Check screenshots and board files for private information before sharing them.

## License

Lunaria is available under the [MIT License](LICENSE). Bundled decoder and dependency licenses are included in [third-party notices](THIRD_PARTY_NOTICES.txt).
