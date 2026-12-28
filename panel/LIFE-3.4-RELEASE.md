# Life Panel 3.4.0 — verified stable panel updates

**Supported upgrade only:** existing Life Panel 3.3.0 or later, Linux amd64, root-managed standard `x-ui.service`, binary `/usr/local/x-ui/x-ui`, SQLite store `/etc/x-ui`, panel-managed Xray at `/usr/local/x-ui/bin/xray-linux-amd64`. The updater deliberately rejects PostgreSQL, custom paths/service identity, non-amd64, TUIC configurations, unsafe file permissions and foreign/upstream x-ui. It does not install a fresh VPN server. The known Xray 26.12.22 core is not upgraded by this release. Do not use upstream `x-ui update` or run upstream installers over Life.

## What the update does

- Separate `panel-vX.Y.Z` stable release channel in `stailegrow/Life`. Non-draft/non-prerelease tags only, exact filenames, five bounded pages (up to 500 releases; fail closed beyond), newer numeric versions only, no generic latest, no unrelated client release. The admin selects the exact version, and the helper rejects it if the stable feed changes before installation.
- SHA-256 and detached Ed25519 publisher signature checked against the existing embedded Life public key, signing the product-specific message `LifeVPN-update-v1\nlifevpn-panel\n<version>\n<archive-sha256>\n`. Exact archive manifest, allowlisted regular files, Linux amd64 ELF and embedded version checked before downtime. No publisher key comes from the release package.
- Independent, fixed-name systemd update service, OS-level exclusive lock, private root backups in `/root/life-panel-backups`. The main SQLite database and traffic-log SQLite store (when present) get consistent online backups first; after confirming the old unit and children have stopped, the entire panel installation and data tree are snapshotted with exact hashes/permissions, including DB/WAL/SHM, config, key files, and both executables. Unit and environment files are backed up privately and checked, not overwritten. The package changes only the panel executable and its update helper. No service unit, firewall, Xray binary or independent node is replaced. A durable transaction marker blocks a later update after an interruption.
- After replacement, verify the new panel version/PID, the unchanged Xray binary/version, previous listeners, database integrity, inventory and private SHA-256 digests of stable user/client/inbound/link/node configuration metadata, and fresh normal heartbeats for previously online registered nodes. If validation fails, stop and restore the exact stopped snapshot, re-start the old unit, and verify recovery. If stop or recovery cannot be confirmed the status is `MANUAL_RECOVERY_REQUIRED`; no speculative destructive recovery is attempted. Sudden machine power loss or SIGKILL may require manual recovery.

There is a deliberate, short panel/VPN outage during the stopped backup and restart. Arrange a maintenance window. Backups contain secrets and user data; do not publish or transmit them. No automatic backup pruning. Deliberate rollback restores database state as of the selected backup and may undo subsequent user/configuration/traffic changes. The rollback command first backs up the current healthy installation before restoring the selected earlier snapshot.

## Upgrade from Life Panel 3.3.0 (one-time verified bridge)

3.3.0 has no online updater. Obtain the three exact files from the signed [panel release](https://github.com/stailegrow/Life/releases/tag/panel-v3.4.0) over the authenticated administrator connection. Do not download or execute arbitrary scripts as root. The old panel stays running until verification and backup preflight succeed. On the target **supported Life host**, use root-owned mode-0700 staging and mode-0600 files. The following assumes all three files already transferred to the private stage, an operator has verified the server identity, and OpenSSL 3, Python 3, and systemd are present:

```sh
umask 077
cd /root/.life-panel-stage-3.4.0
package=LifePanel-3.4.0-linux-amd64.tar.gz
sha=$(sha256sum -- "$package" | cut -d' ' -f1)
printf '%s  %s\n' "$sha" "$package" | cmp -s - "$package.sha256" || exit 1
# Existing pinned publisher key. The 12-byte prefix is the Ed25519 SPKI header.
python3 - <<'PY'
import base64,pathlib
raw=base64.b64decode('z96lge0uLd3Kmr/kGidg+hI9cH0f5IblP3ukfi32VHs=',validate=True)
assert len(raw)==32
pathlib.Path('publisher.der').write_bytes(bytes.fromhex('302a300506032b6570032100')+raw)
PY
printf 'LifeVPN-update-v1\nlifevpn-panel\n3.4.0\n%s\n' "$sha" > signed-message
openssl pkeyutl -verify -pubin -keyform DER -inkey publisher.der -rawin -in signed-message -sigfile "$package.sig" || exit 1
# Only after authenticity was confirmed, extract the updater from those exact bytes.
tar -xOzf "$package" life-panel-updater.py > life-panel-updater.py
chmod 0700 life-panel-updater.py
systemd-run --unit=life-panel-update --collect --wait --property=Type=exec \
  /usr/bin/python3 "$PWD/life-panel-updater.py" apply \
  --run-id "$(date +%s%N)" --version 3.4.0 --offline-dir "$PWD"
```

The updater repeats signature/manifest verification on its own private copy, then performs the transactional update. Confirm the result from `/etc/x-ui/update-status.json`, `systemctl status x-ui.service` and `/usr/local/x-ui/x-ui -v`. Inspect `journalctl -u life-panel-update.service` locally. Never share unredacted logs/backup contents. If the check or apply is unsupported, leave the original installation unchanged and use separately reviewed maintenance.

Subsequent updates can be selected in the panel's update dialog. Alternatively, use the installed helper inside an independently supervised unit, specifying the exact announced version:

```sh
/usr/bin/python3 /usr/local/x-ui/life-panel-updater.py check --current "$(/usr/local/x-ui/x-ui -v)"
systemd-run --unit=life-panel-update --collect --wait --property=Type=exec \
  /usr/bin/python3 /usr/local/x-ui/life-panel-updater.py apply \
  --run-id "$(date +%s%N)" --version 3.4.1
```

## Rollback

For a deliberate rollback, verify the selected private backup directory name and current version before approving the outage and data-state rollback. Use the currently installed verified helper, or the same verified staging helper if the new binary/helper cannot run:

```sh
systemd-run --unit=life-panel-update --collect --wait --property=Type=exec \
  /usr/bin/python3 /usr/local/x-ui/life-panel-updater.py rollback \
  --run-id "$(date +%s%N)" --backup 'BACKUP_DIRECTORY_BASENAME'
```

Never supply a path outside `/root/life-panel-backups`. An interrupted run with `/root/life-panel-backups/life-update-active.json` must be reviewed before running anything else. If its `phase` is `snapshot-ready`, verify the recorded backup and use the exact rollback name with the verified staging helper; it restores only after confirming the panel/Xray processes are stopped. If it is `preparing` and the stopped snapshot manifest does not exist, the release files have not yet been replaced; inspect the original service/executables and recover them under operator supervision, then clear the marker only after confirming the original state. Never remove the marker to bypass a failed recovery. For uncertain recovery retain all backups; do not restart repeatedly or delete WAL/SHM by hand.

## Build and publish

Use Go 1.27.3, Node 26, pinned dependencies, and a Linux amd64 compiler with CGO for the bundled SQLite driver. The focused UI test config (`cd frontend && npx vitest run --config vitest.update.config.ts src/test/panel-update-modal.test.tsx src/test/i18n-dead-keys.test.ts`) avoids the optional browser/Storybook project; the normal full project remains available separately. Build frontend, tests and a static amd64 binary (`go build -trimpath -buildvcs=false -tags 'netgo osusergo' -ldflags '-s -w -linkmode external -extldflags -static'`). Use `python3 scripts/package-life-panel.py --binary /abs/path/x-ui --version 3.4.0 --out /private/output`; the archive is deterministic for the same binary and helper. Its detached `.sig` must be produced only by the existing authorized publisher signing process (same pinned public key as the clients; product **lifevpn-panel**), not by an ad-hoc key. Verify exact package bytes, tag/source revision, release assets, negative tests and isolated upgrade/rollback first. This upgrade package contains no Xray executable, database, private signing key, passwords or subscription data. Source and license obligations are in this repository. Do not run any upstream release workflow against Life.
