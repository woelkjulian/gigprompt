<p align="center"><img src="docs/logo.svg" alt="GigPrompt" width="520"></p>

# GigPrompt

Lyrics teleprompter for a Raspberry Pi hidden in a stage monitor box. Singers join the Pi's Wi-Fi, upload lyric PDFs from their phones, arrange them into sets and reorder them on the fly. A USB footswitch turns pages. Tablets can mirror the stage screen.

- **Phone UI** `/`: Show (remote), Sets (drag & drop), Songs (upload, edit, singer colours), More (singers, status).
- **Stage screen** `/display?role=box`: Chromium kiosk on the Pi.
- **Tablets** `/display`: follow the stage screen with their own text size, or browse freely. ⏯ shows backup stage controls.
- **Status** `/status`: health checks, diagnostics download, backup and restore.

## Development

```
. ./.envrc          # keeps Go caches in .go/
make test
make run            # http://localhost:8080, data in ./data
```

`testdata/sample-pdfs/` has 18 made-up lyric PDFs for trying it out: enough for four sets, including long multi-page songs, `@Anna`/`@Ben`/`@Chris` singer markers (add those singers under More to see the colours), a scan without text, and a Word-style export. Regenerate them with `make samples`.

Needs Go and poppler (`pdftotext`, `pdfinfo`, `pdftoppm`). To try the stage screen on a laptop, open `/display?role=box`: the arrow keys act as the footswitch, `+`/`-` change the text size.

## Lyrics markup

PDFs are converted to text on upload; edit the text in the Songs tab. A line consisting only of `@Anna` colours the following lines in Anna's colour, `@Anna+Ben` gives a duet gradient and `@all` resets. Blank lines separate verses, and a verse is kept on one page where possible. If the text extraction is unusable (e.g. a scan), the song shows the original PDF pages instead.

## Setting up a Pi

1. Flash **Raspberry Pi OS Lite (64-bit)** with Raspberry Pi Imager. In its settings, set a user and enable SSH.
2. `make bundle`, then edit `bin/gigprompt-setup/setup.conf` (Wi-Fi name and password).
3. Copy `bin/gigprompt-setup` to the card's boot partition (it shows up on the Mac as `bootfs`).
4. Boot the Pi with screen, network cable or temporary Wi-Fi, and the GIGPROMPT stick (format it with `deploy/format-stick.sh` first). Then:
   `sudo bash /boot/firmware/gigprompt-setup/install.sh && sudo reboot`

**Spare cards:** clone the finished card on the Mac (`diskutil list`, then `sudo dd if=/dev/rdiskN of=gigprompt.img bs=4m`) and flash the image with Imager → "Use custom". Cards hold no song data, so all copies are identical.

## Layout

```
cmd/gigprompt       main: config, logging, wiring
internal/store      SQLite (pure Go), migrations, snapshot/restore
internal/lyrics     marker parser, PDF import via poppler
internal/navigator  next/prev over program → sets → items → pages
internal/footswitch evdev reader, tap/hold
internal/web        HTTP API, SSE, embedded static UI
internal/diag       status checks, diagnostics and backup zips
deploy/             install script, systemd units
```

## License

Copyright (C) 2026 Julian Woelk

GigPrompt is free software under the [GNU General Public License v3.0](LICENSE) (GPL-3.0-only): you may use, change and share it, but anyone who distributes it, modified or not, must pass on the source under the same license. The vendored `internal/web/static/vendor/Sortable.min.js` keeps its own MIT license.
