# Phone Remote

Control your Windows PCs from your phone: see the screen, move the mouse with a
trackpad or by touch, type, use shortcuts, switch monitors, share the clipboard.
Built for one person (you), over your private Tailscale network.

- **No codes after the first time.** Each phone is paired once per PC by scanning a QR code.
- **Nothing runs in the background.** The PC side starts only when you (or Jarvis) start it,
  and closes when you end the session or after 20 minutes with no phone connected.
- **Full access.** With the one-time install it also works on the lock screen and on
  admin (UAC) prompts, and can send Ctrl+Alt+Del.
- **Portrait and landscape**, phone or tablet, iPhone or Android. No app store.

## Set up a PC (once per PC, about 2 minutes)

1. Make sure **Tailscale** is installed and signed in on the PC, and on your phone, with the same account.
2. Get this folder onto the PC (clone or download the repo).
3. Double-click **`scripts\Install.cmd`** and say Yes to the Windows admin prompt.
   It copies the program to `C:\Program Files\PhoneRemote`, registers an on-demand
   service (stopped until asked), starts a session and opens the **Pair a phone** page.
4. If the page shows a yellow box about **HTTPS**, click its link and switch on HTTPS
   for your Tailscale account (one time for the whole account), then Stop and start again.

Repeat on the second PC.

## Set up the phone (once)

1. Turn Tailscale on, on the phone.
2. Point the camera at the QR code on the PC and open the link. It says **Paired**.
3. Follow the on-screen steps to **Add to Home Screen** (iPhone: Share button, then
   Add to Home Screen. Android: Install app). Open **Remote** from the home screen.
4. Say yes to **Lock the app with Face ID / fingerprint** when it asks.
5. For the second PC: in the app tap **Add a PC**, pick it, and type the 6-digit code
   that PC's Pair page shows.

## Every day

Ask Jarvis to open it, then open **Remote** on the phone. It connects by itself.

| What | Command (what Jarvis runs) |
|---|---|
| Start a session | `"C:\Program Files\PhoneRemote\phoneremote.exe" start` |
| End it | `"C:\Program Files\PhoneRemote\phoneremote.exe" stop` |
| Is it running? | `"C:\Program Files\PhoneRemote\phoneremote.exe" status` |
| Pair another phone | `scripts\Pair a phone.cmd` |

Starting needs no admin rights and no prompt. You can also end the session from the
phone: **More, End session and close on PC**.

## Using it

**Portrait:** the PC screen is on top, a laptop-style trackpad with left and right
buttons is underneath. **Landscape:** the PC screen fills the phone and the whole
screen is the trackpad; the tools are in a rail on the right.

| Gesture | Trackpad mode | Touch mode |
|---|---|---|
| Slide one finger | move the pointer | scroll what is under your finger |
| Tap | left click | left click where you tapped |
| Tap twice | double-click | double-click |
| Tap, then drag | drag (hold the left button) | drag |
| Hold | right-click | right-click there |
| Two-finger tap | right-click | right-click |
| Two-finger slide | scroll | pan the zoomed picture |
| Pinch | zoom the picture | zoom the picture |

The bottom bar: **Keyboard** (your phone keyboard plus a row of PC keys; tap
*Shortcuts* for Copy, Paste, Alt+Tab, Task Manager and more), **Trackpad / Touch**
switch, **Zoom**, **Screen** (pick a monitor), **Clipboard** (send text, read the PC
clipboard), **More** (picture quality, pointer speed, Ctrl+Alt+Del, Lock the PC, end session).

Ctrl, Alt, Shift and Win are sticky: tap Ctrl then type `c` for Ctrl+C. Tap one twice to
press it on its own (Win twice opens Start).

## How it is secured

- Reachable only inside your Tailscale network, over HTTPS that Tailscale provides
  (`https://<pc>.<tailnet>.ts.net:8443`). Nothing is opened to the internet or your Wi-Fi.
- Only paired phones can connect. A pairing code is 6 digits, lasts 10 minutes and
  dies after 6 wrong tries. The PC stores only a hash of each phone's key.
- Remove a phone any time on the PC's Phone Remote page (**Paired phones, Remove**).
- The Face ID lock is a lock on the app on your phone; pairing is what the PC trusts.
- One phone controls a PC at a time; a new connection takes over from the old one.

## If something is off

- **"Not started" in the app:** the session is not running on that PC, or the PC is asleep or off.
- **Yellow "protected screen" message:** that PC was started without the install; run `Install.cmd`.
- **Can't install to home screen / no Face ID:** HTTPS is not on yet (step 4 above).
- **Picture slow on cellular:** More, Picture, Fast.
- Logs: `C:\ProgramData\PhoneRemote\host.log` and `service.log`.
- Remove everything: `scripts\Uninstall.cmd`.

## For developers

Go 1.26+. `./build.sh` cross-compiles `dist/phoneremote.exe`. The phone app is plain
HTML/CSS/JS in `web/`, embedded into the exe. `phoneremote host --dev 127.0.0.1:47800`
on Linux/macOS runs a synthetic screen for working on the phone UI.

| File | What |
|---|---|
| `main.go` | commands |
| `server.go` | web server, pairing, PC control page |
| `client.go` | one phone connection: input in, screen tiles out |
| `platform_windows.go` | screen capture, mouse/keyboard, clipboard, secure-desktop handling |
| `service_windows.go` | on-demand service, install/uninstall |
| `tailscale.go` | address and HTTPS through Tailscale Serve |
