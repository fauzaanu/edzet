# Edzet Remote for Android

## Connect your phone

**Pair only a phone you trust.** Pairing immediately grants access to the current project, including Chat and file actions. No extra toggle or manual refresh is needed. Anyone using the phone can send prompts through your desktop accounts. AI tools can change existing files. On supported computers, the phone can also see sensitive content on signed-in Browser pages and take actions in your signed-in session.

1. Open Edzet normally on your computer and open the project you want to share. Join the same Wi-Fi network on both devices.
2. Open **Settings → Phone** on the computer, select **Same Wi-Fi** and choose **Connect phone**. Allow local network access or incoming connections for Edzet if your computer asks.
3. Open Edzet Remote on Android, tap **Scan QR code**, allow the camera and point it at the code on your computer. Only scan a code from your own computer. Keep the code private. Anyone who scans it first gets access to this project.
4. Select a file on the phone. For files other than Browser files, **Open on desktop** asks the editor to show the file and waits for confirmation. Selecting a Browser file opens it on the desktop automatically.
5. Close Edzet Remote when you're done. Reopen it to reconnect automatically. On macOS, closing a paired Edzet window keeps the app running. Quitting Edzet pauses access until you reopen it with the same project.

Local pairing needs no terminal, USB connection or separate server. Sharing is unavailable in Safe Mode. A code expires after two minutes or the first successful pairing. Closing the dialog leaves a pending invitation available until it expires or you cancel it.

## Move between files and Chat

Use **Files**, **Workspace** and **Chat** to move between the project list, reader and conversation. Switching tabs keeps your place and your draft. On wider screens the tabs move to the side. Tablets can show Workspace and Chat together.

Tap the project name to open the **Quick switcher**. Use Recent, Files or Chats to jump within the project. On supported desktops, choosing a different project under Projects also changes the project on your computer. Finish or copy unsent drafts first.

Pull down on Files to refresh. Expand **Usage / Quota** to see the limits reported by your desktop providers, where available.

## Use the live Browser

With Browser enabled on macOS (CEF) or Windows (WebView2), the phone shows updated images of the active, visible Edzet tab for that Browser file. Only the rendered page is shared. The phone does not mirror the rest of the desktop or load the site in an Android browser. Linux does not support live viewing or control.

- Tap to click, swipe vertically to scroll, or use **Go back**, **Go forward** and **Reload page**. Pinch to zoom on the phone. When zoomed in, dragging pans the image before scrolling the page at its edge.
- On supported desktops, focus a field on the page and use the keyboard control to send text. Check the page before resending text after a disconnect. If live viewing stops after you hide the page, switch tabs or open a dialog, bring the intended page back into view, dismiss any dialog and tap **Try again**.
- Choose **Browser Trail** for the saved page tree, including filtered titles and the active page marker. Browser Trail omits addresses and annotations and works without live capture. Choose **Live browser** to return.

## Read saved files

Pairing gives the phone access to the current project’s file and folder list, chat counts, search, saved previews and **Open on desktop**. File previews use the last saved version. Search includes file titles, rendered Markdown text, slide text, sheet names and literal cell values. It skips Browser history, speaker notes and formulas.

- Markdown files, including plugin-defined Markdown types, have **Pages**, **HTML** and **Markdown** views. The Markdown reader receives filtered source and selected text styles. **HTML Design** appears for files with saved design CSS while the desktop plugin is enabled.
- Swipe between rendered slides or tap a thumbnail to jump. Use **Fit** to reset the zoom. In paginated documents, use **Go to page** or tap a failed page to retry. Spreadsheets show saved sheets, calculated values and a formula bar.

Some media may appear as placeholders. Large previews may be shortened or unavailable. Each reply is limited to 1 MiB. PDF previews up to 32 MiB and workbook previews up to 8 MiB can arrive in multiple replies. A change during transfer can interrupt a preview.

## Chat and file actions

Open **Chat** to start a conversation or read, rename, archive and restore project chats. On supported desktops, you can follow and stop a run started on either device. Expand a tool group to inspect its steps. Open a sub-agent card for a read-only conversation and use Back to return to the parent.

During a run, **Queue** saves a text follow-up for later and **Steer now** sends a change immediately. Tap **Queued** to review or cancel pending messages. Scheduled follow-ups appear at the end of the conversation. Use the follow control to turn off file suggestions from the agent.

Use the paperclip to choose up to eight images or documents, 8 MiB total. Remove a file with the × beside its name. Files stay in the phone draft until you press **Send**. Sending transfers them to the paired computer for processing by the selected AI provider. Desktop file type checks still apply. An interrupted send keeps the draft. Check the conversation before retrying.

**Chat options** applies to the next message and saves with that conversation when sent. **Manual** sends the selected skills. **Auto** lets the AI read enabled skills on demand. Turn **Sub-agents** off to prevent delegation for the turn. Attachments and options require a desktop version that advertises support.

For dictation, tap the microphone and grant microphone permission. Android 12 or newer and an installed on-device speech recognizer with the appropriate language are required. Tap Stop to finish or × to cancel. Review the transcript before sending. Edzet never sends audio to the computer or falls back to a cloud speech service.

Set up providers on the computer. Sign in to installed CLI providers such as Codex, Claude Code or Antigravity, or enable a provider plugin. For OpenRouter, enter your API key in the bundled plugin’s desktop settings. The phone uses the desktop’s available models and supported thinking levels. Provider credentials stay on the computer.

New chats use the desktop’s saved provider and model when available. Existing chats keep their own selections. The picker reflects desktop favorites and saved thinking levels. Android remembers your pins, model choices and thinking levels locally.

You can create folders, notes, presentations, spreadsheets and Browser files. You can also rename and reorder files and folders, and move or duplicate files. The sidebar has no delete action or direct body editor. If an action conflicts with a desktop save, check the latest version before trying again. Check the desktop after a dropped connection to avoid repeating a completed change.

## Reconnect or unpair

- Keep the computer awake with Edzet running. If the connection drops, the workspace stays open and live Browser images are cleared. Tap **Retry** to reconnect immediately. Check the desktop before repeating any unconfirmed action.
- A Quick Tunnel ends when Edzet quits. After repeated connection failures, choose **Scan new QR code** and use a fresh code from your computer. When the desktop supplies a local address, the phone tries it first and falls back to the tunnel.
- To revoke access, choose **Settings → Phone → Unpair phone → Unpair** on the computer. On Android, **Forget desktop** removes the saved connection from that phone only. If the phone is lost, unpair it on the computer.
- Local pairing remembers one private IPv4 address and port. Guest Wi-Fi can isolate devices, and VPNs can affect address selection. If the computer changes address, or pairing was interrupted after scanning, unpair on the computer, forget the desktop on Android and scan a fresh code.

## Optional internet relay

For separate networks, choose **Settings → Phone → Internet relay** and enter a trusted origin such as `wss://relay.example.com` before generating the code. Both devices connect outbound. No hosted service is included.

For development, `go run ./cmd/edzet-relay` listens on `127.0.0.1:8787`. A TLS proxy must forward WebSocket upgrades on `/v1/desktop` and `/v1/phone` and preserve the `X-Edzet-Room` header. Keep the cleartext listener private.

An optional [named Cloudflare Tunnel](https://developers.cloudflare.com/tunnel/get-started/) can route a dedicated published hostname to `http://127.0.0.1:8787` with `cloudflared` on the relay host. Route only the two WebSocket paths to the relay and reject other paths. Never point the tunnel at the desktop app, its LAN pairing port or a vault. Enter the WSS origin without a path in Edzet. A published hostname makes the relay publicly reachable. Plan for abuse limits and avoid logging request headers. Pairing works locally without publishing anything.

## Scope and security

- The invitation contains a random 256-bit key and endpoint. The first encrypted file list delivers a separate random key for future connections. The computer stores it under a dedicated service in the platform credential backend (Keychain on macOS). Android encrypts its saved pairing with an Android Keystore key and excludes the file from backup.
- Fresh challenges and HMAC-SHA-256 derive separate AES-256-GCM keys for each direction. Ordered counters reject replay. The relay can observe traffic metadata. This prototype has no forward secrecy, production denial-of-service protection or independent security review.
- A conflict, modal, pending save or renderer timeout can prevent confirmation. Check the desktop before repeating an unconfirmed open. Reconnecting never retries a navigation command.

## Headless developer checks

Run the commands below from the repository root with JDK 17 and Android SDK 35. Minimum Android version is Android 9 (API 28). Use a dedicated headless emulator with no existing pairing and no concurrent instrumentation runs. Keep the same Edzet debug signing directory for subsequent updates.

The integration test transfers a fresh QR image to the debug app, decodes it with ZXing and connects via the emulator’s host alias. It exercises the encrypted connection, a temporary SQLite vault, the Wails event processor and the Svelte editor in headless Chromium. A Chromium fixture exercises Browser taps and scrolling. It does not exercise native CEF or WebView2 capture. No device camera or physical Wi-Fi is required for this automated test.

```sh
go test ./internal/remote/... ./internal/browser ./internal/browser/cef
export ANDROID_USER_HOME="$PWD/agentdocs/_remote-android/home"
mkdir -p "$ANDROID_USER_HOME"
(cd android && ./gradlew testDebugUnitTest assembleDebug assembleDebugAndroidTest)
export ANDROID_SERIAL=emulator-5554  # replace with your isolated emulator serial
adb install -r android/app/build/outputs/apk/debug/app-debug.apk
adb install -r android/app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
npm ci --prefix frontend
npm install --prefix agentdocs/_remote-checks playwright-core@1.65.2
agentdocs/_remote-checks/node_modules/.bin/playwright-core install chromium
export NODE_PATH="$PWD/agentdocs/_remote-checks/node_modules"
(cd frontend && node tests/remote/consent.mjs)
EDZET_ANDROID_TEST_EMULATOR="$ANDROID_SERIAL" \
  go test -count=1 -v -run '^TestAndroidRemote$' ./cmd/edzet
```

Inspect pairing screenshots under `agentdocs/_remote-consent/pairing/` and desktop captures under `agentdocs/_remote-checks/`. Synthetic phone captures are in the debug app's private files directory. The ordinary Go tests run without Android or Chromium.
