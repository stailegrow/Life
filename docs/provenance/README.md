# Source provenance

`source-snapshots.json` records exact source commits and SHA-256/size for each exported tracked file. An export includes each component’s source, license, third-party notices and tracked build inputs. The local repositories, private configuration, credentials, real profiles, server state, build caches and signing material are not included. No component Git history was imported.

The exported macOS, Windows, Android and Android TV source corresponds to the 3.4.0 release candidates; the files and versions are listed in the manifest. Binaries are generated and signed separately, not committed to this source tree. Public update verification keys and test fixtures remain in source.

## Export exclusions

- Component-level `.github` and `.vscode` entries: legacy automation and machine/dev settings are not enabled in the canonical project. See the manifest for exact paths.
- Panel `media/APIKey1.PNG`, `media/APIKey2.png`, `media/token.png`, `media/newbot.png`, `media/user-id.png` and `media/botfather.png`: optional legacy upstream illustrations that may reveal credentials or identifying information; omitted for privacy. This does not affect the panel build. Their original files remain untouched in the upstream-derived local source. A repository-wide filename reference check found no current documentation references to these six images.
- Panel upstream Windows OpenSSL Light installer MSI: excluded because the current Life panel target is Linux. Obtain a verified upstream installer separately if Windows panel packaging is required.

The four tracked Windows Electron packaging inputs under `clients/windows/build/` are explicitly included; untracked and generated build output is excluded. Panel upstream install/release URLs are not canonical Life installation methods. Build instructions and notices remain component-specific; see [root licensing](../../LICENSE.md) and [third-party notices](../../THIRD_PARTY_NOTICES.md).

The [documentation overlay](docs-overlay.json) describes the documentation-only refinements on main after the initial source snapshot; original per-file hashes remain in the manifest and the release source tags must target the exact initial snapshot, not the subsequent docs commit.
