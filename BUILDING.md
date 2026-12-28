# Building and releasing Life VPN

Life is a multi-component repository. Build one component at a time from the exact source tag. The four clients use independent release feeds; the panel is a separate GPL-3.0 project.

The initial source snapshot `d30e990f74e246145e7be286b24a8e39859d519e` contains client version 3.4.0 and panel version 3.3.0. See [source provenance](docs/provenance/). Third-party binaries are fetched or built from the pinned versions recorded in each component, not from arbitrary “latest” URLs.

## macOS (Intel and Apple Silicon)

Requires macOS 14+, an Xcode toolchain with macOS SDK, Swift and the shell tools used by the bundled scripts. Run in an isolated disposable test environment with the permissions required by the tunnel smoke test, not on an active production VPN host. In `clients/macos/`:

```sh
bash Scripts/check-release-discovery.sh
bash Scripts/check-tunnel.sh
ARCH_FLAGS="--arch arm64 --arch x86_64" bash Scripts/release.sh
LifeVPN.app/Contents/MacOS/LifeVPN --self-check
codesign --verify --deep --strict LifeVPN.app
```

The local convenience script produces a ZIP with an ad-hoc-signed app. That alone is **not** an official updatable release. Coordinated 3.4.0 explicitly blocks `Scripts/release.sh --publish`. Use the authorized native release workflow in its controlled signing environment; it must pass the native tunnel/self-check gates and package a universal app. Verify exact archive SHA-256, expected bundle ID/version, both architectures, code signature and the publisher Ed25519 update signature against the pinned public trust anchor with `Scripts/verify-update.swift`. The update signature is distinct from macOS code signing. Never generate a replacement publisher key to get a build released.

## Windows (x64)

Requires Windows 10/11 x64, Node.js 22, npm, Git Bash and the toolchain for the native helper. The stubbed native error test also requires Python and Clang/GCC on a compatible macOS/Linux host; the native Windows build/test is separate. In `clients/windows/`:

```sh
npm ci
bash scripts/fetch-xray.sh
npm test
npm run test:memory
npx electron-builder --win --x64 --publish never
```

On a separate macOS/Linux development host, run `npm run test:native` with Python and Clang/GCC to check stubbed Windows helper error handling. The release is the installer and portable ZIP. Run the existing native CI checks on Windows, not only an Electron renderer check on another OS. The publisher signature for the updater is made with `scripts/sign-update.js` in the authorized signing environment; it is a detached Ed25519 signature, not an Authenticode certificate. Use `scripts/verify-release.js <version> <setup> <zip> <extracted-portable-directory>` to verify the actual finished installer signature and portable payload. Reject any signer/hash/version mismatch. Do not instruct users to bypass OS warnings indiscriminately.

## Android and Android TV / Google TV

Requires JDK/JBR 17 or a compatible supported Android Studio JBR, Android SDK API 37 and the NDK/Go toolchain required by the pinned libXray script. Gradle is pinned to 9.7.1 in `gradle/wrapper/gradle-wrapper.properties` (including distribution checksum). Use that installed Gradle distribution; wrapper executables/JAR are not bundled in the source snapshot.

Run the following separately in `clients/android/` or `clients/android-tv/`:

```sh
bash Scripts/build-libxray.sh
gradle testDebugUnitTest assembleDebug
```

The native script builds the pinned Xray/libXray sources; debug APKs are for local testing only. Phone APK contains ARM64; TV APK contains ARM64 and ARMv7. Test the TV launcher and D-pad on a real device, as well as LAN pairing, screen layouts, VPN permission, network and connection lifecycle; host previews are not hardware tests.

For an official release, use the existing protected publisher configuration in an isolated signing workspace and run `gradle testDebugUnitTest assembleRelease` (TV supports `LIFE_TV_SIGNING_PROPERTIES` pointing to the existing external protected config). Do not copy credentials or signing properties into the canonical source tree. The Gradle release task **can emit an unsigned APK** if the signing configuration is missing, so task success is insufficient. Verify the final APK with Android SDK tools:

```sh
apksigner verify --verbose --print-certs /path/to/validated.apk
zipalign -c -P 16 -v 4 /path/to/validated.apk
aapt dump badging /path/to/validated.apk
```

Check APK v2 signature, the exact SHA-256 of the certificate against the corresponding client update pin, exact application ID, release versionName and increasing versionCode, expected supported ABIs, and 16 KiB native ELF alignment. Phone: `com.stailegrow.lifevpn`, TV: `com.stailegrow.lifevpn.tv`. Never promote a debug-signed, unsigned, or differently signed APK, even when its filename and version match.

## Panel

Panel source is GPL-3.0 and based on [3x-ui](https://github.com/MHSanaei/3x-ui). Requires Go 1.27.3 (see `panel/go.mod`), Node.js 26 (see `panel/.nvmrc`), npm and the documented native toolchain. In `panel/`:

```sh
(cd frontend && npm ci)
make test
make build-fe
go build -o /tmp/life-panel-test .
```

Use the local Makefile for lint/test/build checks; test against an isolated database and loopback endpoints before any package is approved. The embedded panel version is **3.4.0**. A separate verified `panel-vX.Y.Z` upgrade channel is provided for supported existing Life 3.3.0+ systemd / SQLite deployments (Linux amd64). A fresh public installer is not included. See [the verified Life update and rollback contract](panel/LIFE-3.4-RELEASE.md), and run `python3 scripts/test-life-panel-updater.py` before packaging. Do not run upstream 3x-ui install/update scripts against an existing Life panel. Build/install changes and package publication require their own review, rollback validation and corresponding source, license/attribution obligations. The Go and web sources and upstream build scripts remain independently available under [panel licenses](panel/LICENSE).

## Official releases: exact tags and assets

The canonical GitHub repository is [stailegrow/Life](https://github.com/stailegrow/Life). Use product-specific tags; a generic repository-wide “latest” is not a suitable updater endpoint.

| Component | 3.4.0 canonical tag | Exact release assets |
|:--|:--|:--|
| macOS | `macos-v3.4.0` | `LifeVPN-3.4.0.zip`, `LifeVPN-3.4.0.zip.sha256`, `LifeVPN-3.4.0.zip.sig` |
| Windows | `windows-v3.4.0` | `LifeVPN-Setup-3.4.0.exe`, `LifeVPN-Setup-3.4.0.exe.sig`, `LifeVPN-3.4.0-x64.zip` |
| Android | `android-v3.4.0` | `LifeVPN-3.4.0.apk` |
| Android TV | `android-tv-v3.4.0` | `LifeVPN-TV-3.4.0.apk` |
| Panel (supported upgrade, Linux amd64) | `panel-v3.4.0` | `LifePanel-3.4.0-linux-amd64.tar.gz`, `.tar.gz.sha256`, `.tar.gz.sig` |

For future versions substitute the approved version consistently in tag, filenames and embedded version. Source tags identify the exact immutable source revision; do not move a tag to a docs-only later commit. Each asset must pass all applicable platform gates above. A build log, screenshot, or matching filename is not a signing check.

Maintainer-only, after authorization: first confirm the intended product tag does not exist and the source revision is exact, then create a **draft** with `gh release create TAG --repo stailegrow/Life --target APPROVED_SOURCE_SHA --draft --title "PRODUCT VERSION" --notes-file APPROVED_NOTES FILES...` (the capitalized words are placeholders; supply only the listed verified files). For an existing draft, verify exact tag, target and existing asset names before adding anything with `gh release upload TAG --repo stailegrow/Life FILES...`; never use `--clobber`. Verify bytes, hashes, sizes and signatures again before promotion. Promote coordinated releases only when every required platform has passed and publication has been approved. Independently reverify the public API/asset metadata and publisher trust afterward.

**Legacy transition:** only the 3.4.0 bridge is also distributed once in the old macOS, Windows and Android repositories as `v3.4.0`. Use byte-identical verified assets, signatures and hashes. Do not republish future releases there. Keep old repositories and the bridge publicly accessible at least two months during migration; never delete existing tags, assets or histories. TV has no legacy channel.

**Signing/CI:** old per-component workflow files were deliberately not imported. A future canonical native CI configuration must be separately reviewed and explicitly authorized, use restricted runners/permissions and existing signer provisioning, and fail closed if verification or signing credentials are absent. No credentials, private keys, provisioning profiles, production data or signing properties should be copied to this repository. Do not automatically publish from a push to main.

See [update-channel contract](docs/migrate/update-channels.md), [license boundaries](LICENSE.md) and [third-party notices](THIRD_PARTY_NOTICES.md).
