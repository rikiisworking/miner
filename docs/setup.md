# Setup

- [Requirements](#requirements)
- [Install and run](#install-and-run)
- [Opening it on your phone](#opening-it-on-your-phone)
- [In-page camera over HTTPS](#in-page-camera-over-https)
- [Settings](#settings)
- [Troubleshooting](#troubleshooting)

## Requirements

| | |
|---|---|
| System | Linux or macOS (Intel or Apple Silicon) |
| Go | 1.25 or newer |
| For OCR | git, and either [uv](https://github.com/astral-sh/uv) or Python 3.10–3.12 |

Python 3.13 and later will not work for the OCR engine: there are no matching
`onnxruntime` wheels. With uv you do not need to care, it fetches a suitable Python.

## Install and run

```bash
git clone https://github.com/rikiisworking/miner && cd miner
make ocr-install
cp .env.example .env    # set MINER_PIN
make run
```

`make ocr-install` clones [NDLOCR-Lite](https://github.com/ndl-lab/ndlocr-lite) with
its models into `.deps/` and creates a Python environment beside it. Running it again
is harmless; `OCR_UPDATE=1 make ocr-install` updates.

The first start takes a few seconds while the models load. Your saved words are in
`data/queue.json` and survive restarts. Unlocking does not: after a restart the phone
asks for the PIN again.

<details>
<summary>Installing the OCR engine somewhere else</summary>

```bash
git clone https://github.com/ndl-lab/ndlocr-lite ~/src/ndlocr-lite
uv venv ~/src/ndlocr-lite/.venv --python 3.12
uv pip install --python ~/src/ndlocr-lite/.venv/bin/python -r requirements-ocr.txt
```

Then set `MINER_NDL_ROOT`, `MINER_NDL_PYTHON`, and `MINER_NDL_WORKER` (see
[Settings](#settings)). `make ocr-env` prints the values currently in effect.

</details>

## Opening it on your phone

Put the phone on the same Wi‑Fi as the computer and open the `http://192.168.…:8080`
address that `make run` prints.

Browsers only give web pages the camera over HTTPS, so on this address you will see
**Choose photo** instead of a live preview. On a phone that button also offers to take
a new picture, which is usually the sharper option anyway.

If the page does not load, the computer’s firewall is the usual reason. Allow incoming
TCP on port 8080, for example `sudo ufw allow 8080/tcp` on Ubuntu.

## In-page camera over HTTPS

`make run-tunnel` starts miner behind a temporary
[Cloudflare quick tunnel](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/do-more-with-tunnels/trycloudflare/),
which gives the phone an HTTPS address. It needs
[`cloudflared`](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/)
but no account. Open the `https://….trycloudflare.com` URL it prints.

> [!WARNING]
> While the tunnel runs, anyone who has that URL can reach your PIN page, and your
> photos pass through Cloudflare on their way to your computer. Use a long PIN, and
> stop the tunnel with `Ctrl+C` when done. After ten wrong PINs in a minute everyone on
> the tunnel has to wait, you included, because miner cannot tell visitors apart there.

In this mode miner listens only on the computer itself. Set `MINER_ADDR=:8080` to keep
the Wi‑Fi address working as well.

## Settings

Settings come from the environment or from `.env` in the directory you start miner in.
The environment wins.

| Variable | Default | Meaning |
|---|---|---|
| `MINER_PIN` | required | The PIN that unlocks the app |
| `MINER_ADDR` | `:8080` | Listen address. `127.0.0.1:8080` keeps phones out |
| `MINER_DATA_DIR` | `data` | Where `queue.json` lives |
| `MINER_NDL_ROOT` | `.deps/ndlocr-lite` † | NDLOCR-Lite clone |
| `MINER_NDL_PYTHON` | its `.venv` † | Python with the OCR dependencies |
| `MINER_NDL_WORKER` | `scripts/ndl_ocr_worker.py` † | miner’s OCR worker script |
| `MINER_NDL_DEVICE` | `cpu` | `cuda` for an NVIDIA GPU on Linux |
| `MINER_NDL_ENABLE_TCY` | off | `1` handles 縦中横, horizontal digits in vertical text |
| `MINER_WEB_ROOT` | embedded | Serve `web/` from disk while editing it |

† Set by the `make` targets. When starting the binary directly, set them yourself.

## Troubleshooting

| Problem | Try |
|---|---|
| Phone cannot connect | Same Wi‑Fi? Not a guest network? Port 8080 open? |
| “Too many PIN attempts” | Wait a minute |
| “No text found” or garbled sentences | Fill the frame, hold the phone parallel to the page, avoid shadows |
| `OCR engine: …` at startup | Run `make ocr-install`, and start with `make run` |
| Sentences in a list instead of on the photo | The engine’s text and line positions disagreed. The list works the same way |
