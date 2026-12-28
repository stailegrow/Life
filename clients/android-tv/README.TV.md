# Life VPN TV — Android TV / Google TV

Independent Android TV / Google TV client; prior local preview builds are recorded below. Baseline mobile source: `b4b45766d48275f30fb5c0531d18bbb096d54809` (Life VPN 3.3.2). TV application ID `com.stailegrow.lifevpn.tv`, official version `3.4.0` (code 6), Android API 24+, ARM64 and ARMv7, standard and Leanback launchers, no touchscreen requirement. Samsung Tizen / LG webOS are not supported.

## Build

- Exact Xray-core 26.12.22 commit `cb0b20ee851d`, libXray `e9e895a8aa1665e3232f59776759c101cb703751`.
- `Scripts/build-libxray.sh` builds pinned Android ARMv7 and ARM64 from sources. Native AAR used for local candidate: SHA-256 `866482578444dc79921115d2ba61881cfa338f342dce83535520d59ffc4a2a4b`. Both embedded `libgojni.so` binaries have 16KiB LOAD alignment. Source/native versions are recorded in XRAY_VERSION, XRAY_CORE_VERSION and LIBXRAY_COMMIT.
- Run Gradle `testDebugUnitTest assembleDebug`. Android Studio's JBR, Android SDK and NDK are required. Debug test APKs use Android debug signing. The owner-authorized official Life TV release uses the established Life publisher identity and pinned public certificate; the key/config stays outside this tree. Set `LIFE_TV_SIGNING_PROPERTIES` to the absolute path of the existing protected publisher properties file and run `testDebugUnitTest assembleRelease`; no signing material is copied or committed.
- The TV client uses only the canonical product-specific `stailegrow/Life` release feed (`android-tv-v3.4.0`, `LifeVPN-TV-3.4.0.apk`); no phone APK or legacy feed fallback. Signed artifacts use publisher certificate pinning.

## TV UI and data

D-pad navigation with visible focus, left desktop-style rail, adaptive one/two/three-column server area, 5% safe area, normalized TV font/target sizes across HD/FHD/4K and 4:3/16:10/21:9 screens. TV home/servers, routing, statistics, log and settings retain the existing Life VPN connection/subscription implementation. TV input accepts links/subscriptions via remote keyboard or local paste. The TV key store encrypts private subscription and source-link records with Android Keystore AES-GCM and atomic writes; unreadable existing data is not overwritten. Backups disabled. TV and phone have separate sandboxed settings and credentials. Background animation defaults off for lower-powered TV boxes; can be enabled in Settings.

## Verification boundaries

Host Compose rendering uses real production UI composables with non-routable synthetic nodes. The local Mac has no attached Android device and no Android TV emulator image. The historical test APK is installable locally; hardware remote/IME/VPN permission and tunnel operation still require verification on a real TV; no live VPN or production server changes were performed for this prototype. The host preview cannot simulate actual remote pointer dispatch; component-tree focus target semantics and geometry are inspected instead. The Android Keystore runtime itself also requires a device, while the authenticated AES-GCM envelope is covered by JVM tests.

Local candidate: `dist/local-tv-preview/LifeVPN-TV-3.3.2-tv.1-universal.apk` (101,754,352 bytes; SHA-256 `56a0a7f78b3e9d50ef74c3d806022a2ef8c4de46d0fb7fffd6eea457dc57a7c0`). 97 JVM tests passed. APK v2 debug signature verified; all eight included ELF libraries have 0x4000 LOAD alignment and zipalign -P 16 passes. The host component tree at six resolutions and two other pages shows every visible TV action fits inside the 5% safe area, with ≥48dp normalized target height. Final local previews are in `build/previews-final`.

## TV QA + local pairing, preview 3.3.2-tv.2

Current additional local candidate: `dist/local-tv-qa-pairing/LifeVPN-TV-3.3.2-tv.2-universal.apk` (101,973,924 bytes; SHA-256 `6fc8a8cb689e823d15fb343de3618c2607cf5b717411e029eeab6ef5fd6f9626`). Version code 2, same TV application ID and previous Android debug certificate; native/asset payload 261 entries byte-identical to tv.1. No public release or mobile changes.

The + Add entry now displays a one-time QR on the TV. Scan using Life VPN on the phone and explicitly choose saved subscriptions to transmit; TV receives an encrypted authenticated packet and then asks for a separate local import confirmation. Both devices must be on the same private subnet (Wi-Fi or TV Ethernet connected to the same LAN). Session expires after 120 seconds; bound private IPv4 ephemeral TCP port, AES-256-GCM request/ACK with direction-specific AAD, strict length/scheme/subnet validation, one accepted authenticated request, listener closed before ACK, replay rejected, key wiped on terminal exit. No server, cloud, public port or subscription URL in the QR. Android 17 local network permission is requested after the user opens pairing; cancel, expiry, manual entry and offscreen stop close the local listener. The receiving TV displays subscription names and hosts only; existing URLs skipped, incomplete failed/canceled imports cleaned up. The QR in any screenshot is a deliberately expired demonstration with no active listener.

### Functional QA coverage

106 JVM tests passed (including exact input/remote activation reducer, AES-GCM envelope, real loopback authenticated request/ACK, wrong key, malformed size, expiry, cancel, replay and private subnet policy). 58 actual Compose `RootForTest` semantic OnClick callbacks were executed and matched fake-backend observations; remove-dialog open actions, SetText and disabled controls additionally verified. No live VPN, real subscription, or production endpoints used.

| Control | Actual host observation |
| --- | --- |
| Menu Home, Servers, Routing, Statistics, Log, Settings | Six named semantic actions emitted respective page callback |
| Add from sidebar, empty Home, Home hero, Servers | All four opening origins observed; keyboard/manual and QR paths available |
| Connect and disconnect | Chosen server ID observed when disconnected; actual active ID when connected and a different node selected |
| Select server, refresh subscription, measure ping | Correct callback and synthetic ID; final two rows of 40-node list both reachable in real scrolled LazyColumn and clicked |
| Remove node/subscription | Real confirmation open semantics; actual shared confirmation form cancel/confirm actions invoked separately |
| Theme five choices, language RU/EN, three behavior toggles | All 10 expected callbacks |
| Routing two presets, isolation, direct domains, app picker, rule refresh, route check | All seven actual actions routed to fake callbacks; no live route checks/download |
| Statistics speed test | Actual control action invoked fake measurement |
| Log export, All/Tunnel/Direct/Block | Five actual controls invoked fake export/filter |
| Manual import text/paste/confirm/cancel | Actual SetText, paste, submit/cancel; blank disabled confirm, busy disabled confirm/paste and enabled cancel |
| QR retry/manual/cancel and received confirm/cancel | All five actual semantic actions, actual ZXing decode of expired synthetic rendered QR, actual TCP pairing tests |
| Press appearance | Actual held PressInteraction changed 67,110 pixels inside target only; release and cancel pixel-identical to resting frame |
| Remote OK/Enter/NumPadEnter/A, held/repeat/up/cancel | Pure reducer used by actual onPreviewKeyEvent passed repeated/mismatched/canceled/disabled inputs, arrows/Back passed through, no duplicate activation |
| Remote arrows, physical window focus, TV IME, Android permission dialog | Host has no Android window focus: direct FocusRequester and FocusManager moves returned false; not falsely counted as physical D-pad. No AVD/device available. Actual TV verification remains necessary before release. |

QA renders + component trees are in `build/functional-qa/` and `build/pairing-previews/`. Debug test fixtures are isolated to the debug source set. Live TV/phone camera, hardware focus/IME and actual VPN connection are not verified; no upload/public release.

## Canonical-only updater, final local preview 3.3.2-tv.3

Candidate `dist/local-tv-qa-pairing-canonical/LifeVPN-TV-3.3.2-tv.3.apk` (101,508,677 bytes; SHA-256 `031d10d3757bc7e1a76370491bf772eb36fedd785446fdf980dd2230250e9a54`), code 3, previous Android debug certificate `ff745027631964a773b65f1e4f4a71a27e7fd790aafd2c04a63bb29498c91d15`. Both earlier debug candidates remain unchanged. Exact 261 native/assets remain byte-identical; ARM32/ARM64 and 16KiB package alignment confirmed. 111 JVM tests passed, with four additional actual host semantic actions (check on absent channel, download available update, explicit install, retry), all fake only.

Only `stailegrow/Life/releases?per_page=100` is queried; no phone/legacy feed, no global latest, no arbitrary APK. Product tag `android-tv-vX.Y.Z[-tv.N]` requires exact `LifeVPN-TV-X.Y.Z[-tv.N].apk`, SHA-256 metadata, positive bounded file size and monotonic installed version/code. Canonical 404, empty feed or no newer valid TV asset displays no published newer update; absence is not fatal. Unknown/malformed, old, non-TV, wrong-product or invalid digest metadata is rejected. Fixed trusted HTTPS redirect hosts, no auto-download/installation and no auto-external browser. Both full-file size/digest and APK ID/version/code/single current signer are checked against the installed TV app; reverified off the UI thread before system installer. TV installation permission and FileProvider are scoped to validated APKs. Unit tests cover exact identity, previous debug signer continuity, mismatched package/signer/code/version/digest and no published feed. Actual system installer not tested (no TV hardware/emulator). This repository has no public remote and no actual feed publication was performed.

**Historical test-only DEBUG APKs (tv.1–tv.5).** Android does not permit a debug APK to update in place to a release APK signed with a different certificate: remove the preview before the first official production install (this removes its private settings/subscription data), then re-import via approved phone pairing or manual link. Future official builds can update in-place using the authorized, established Life publisher certificate. No production signing material is copied or exported. Physical TV acceptance remains pending.

## Final acceptance preview 3.3.2-tv.4

Local test APK `dist/local-tv-final-preview/LifeVPN-TV-3.3.2-tv.4.apk` (101,508,681 bytes; SHA-256 `16b5b5ce25e580c7e0a769a0a8ca2477918c2c863841915279900c52f7cb228c`), version code 4, same debug signer, both ARM ABIs and 16KiB package alignment, 261 native/assets unchanged. Prior candidates are preserved. 113 JVM tests passed including the additional staged staggered phone/TV release test and deterministic physical LAN interface selection test.

The TV pairing flow explicitly supports TV wired Ethernet and phone Wi-Fi on the same private subnet. Actual selection ignores VPN networks, prefers the active physical connection (otherwise wired) and rejects self, network/broadcast, public and unrelated subnet peers. Synthetic tests cover TV `192.168.10.2` and a phone peer `192.168.10.42`, reject guest/unrelated `192.168.20.42`, and prove a listener with no reachable peer expires/closes. QR instructions and timeout text explain guest Wi-Fi client isolation and retry/manual entry. Real phone camera scan, same-home Ethernet/Wi-Fi communication, guest-isolated network blocking, physical D-pad/IME and live subscription/VPN operation remain unverified hardware flows. No live network configuration, production subscriptions or servers changed.

## Tablet launcher compatibility, local preview 3.3.2-tv.5

The same exported landscape `MainActivity` declares separate `MAIN/LAUNCHER` and `MAIN/LEANBACK_LAUNCHER` filters; Leanback support and touchscreen are optional features. `Life VPN TV` remains a separate app identity with its existing TV banner. This makes the standard launcher discoverable on a tablet without replacing the phone app. On TV only the one activity is exposed to the Leanback launcher. Actual tablet launcher behavior still needs on-device verification.

Local APK `dist/local-tv-launcher-fix/LifeVPN-TV-3.3.2-tv.5.apk` (101,508,701 bytes; SHA-256 `b19495429aa5be52d5b1a585a6f9c0768e0e68d4272b5e2f2ebde723539347dd`), version code 5; same debug signing certificate as tv.4, both ARM ABIs, 16KiB zip alignment. `aapt dump badging` reports standard and Leanback launchable entries for the exact same `MainActivity`. 113 JVM tests pass; 261 native/assets entries match tv.4. No public release.

## Official production release candidate 3.4.0

The owner-approved Life publisher identity signs the separate TV package `com.stailegrow.lifevpn.tv`. Version `3.4.0` code 6, single ARM64/ARMv7 APK `dist/release-3.4.0/LifeVPN-TV-3.4.0.apk`, 87,568,028 bytes, SHA-256 `f62db21d85a8b435b295089d995a0c940bdc7b466f52ef90945a27b2d1c755a3`. Verified public certificate SHA-256 `49022fe4a3c4b1bcc5331c0b4393af38c0bff407b6a62f3808489891e096d682`, APK v2 signature and 16KiB package alignment, and every native ELF LOAD aligned at 0x4000. Both standard and Leanback launchers expose the same activity. All 261 native/asset entries individually SHA-256 identical to tv.5; R8 release adds two ART baseline profiles. Both embedded libgojni ABIs contain the pinned Xray commit cb0b20ee851d. 114 JVM tests passed, including canonical stable TV release selection, rejection of the phone package/asset and publisher signer continuity. No key or properties file copied into TV source.

Canonical tag/path: `android-tv-v3.4.0` / `LifeVPN-TV-3.4.0.apk`. Production signer differs from all old debug previews; a preview developer/test install must be removed before the official installation, and its subscriptions imported again. The [official 3.4.0 APK](https://github.com/stailegrow/Life/releases/download/android-tv-v3.4.0/LifeVPN-TV-3.4.0.apk) is published. Signing and JVM/host Compose verification are not evidence of physical TV D-pad, IME, Android KeyStore, live pairing or VPN end-to-end testing. Actual hardware remains unverified.
