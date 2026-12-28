# Life · evergreen product gallery

These captures show the actual versions in the repository, using the original dark charcoal/orange **Life** palette (not Life Night and not the seasonal theme). Real renderer output uses synthetic subscription names, example nodes, RFC 5737 addresses and demo metrics. The captures do not contain real subscriptions, private keys or production server state.

- **macOS 3.4.0** — official signed app, native isolated demo window, source `5638e140`. Home and Settings.
- **Windows 3.4.0** — exact source `5ce80328`, offline production renderer. Home and Settings.
- **Android 3.4.0** — exact source `38397fb1`, host Compose production UI fixture: connected/disconnected phone, Settings, subscription sharing entry, tablet landscape/portrait and book-fold layout.
- **Android TV 3.4.0** — exact source `b50131e1`, Full HD production Compose renderer: Home and QR transfer. The QR is an explicitly expired synthetic session; there is no active listener or valid subscription embedded. Real Android-device pairing was exercised by the owner; independent physical television D-pad, IME and tunnel QA are still pending.
- **Life Panel 3.3.0** — actual production frontend from source `4a30276d`, isolated loopback fixture API, no production access. Dashboard metrics and names are demonstration data.

[Manifest](manifest.json) records dimensions, source references, original-image SHA-256, stripped metadata and thumbnail hashes. Full-size PNG pixel streams are preserved from the approved captures; compressed JPEG thumbnails retain proportions. The macOS originals show the native window content, cropped only to remove external OS chrome during capture. Click a thumbnail to open its corresponding original.

The [brand cover](life/brand/cover.png) is a 1280×640 promotional graphic composed from authentic Windows, Android and Android TV captures plus the actual mark and palette defined in the Life renderer. [Vector original](life/brand/cover.svg). The architecture diagram is an explanatory illustration, not a product screenshot. Download badges are local branded assets without external tracking.

Previous seasonal screenshot assets have been retired from the current gallery. Release source tags, application artwork, seasonal theme code and Git history remain intact.
