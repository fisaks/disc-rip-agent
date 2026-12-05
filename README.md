# disc-rip-agent

A small program for a Windows computer with a disc drive. It does the disc work for one VID server: it finds discs, rips them, converts and uploads the result. VID decides everything else (what the disc is, naming, which jobs to run) and has all the UI. The agent has no UI beyond a console window.

Specific to VID on purpose: it is not a general ripping tool.

## What it needs

How the agent is used and what VID does with it is described in VID's documentation (`docs/vid/rip-agent.md` in the uxp repository).

On Windows the agent fetches what it needs into its data folder on the first start, pinned and checksummed: FFmpeg, MakeMKV (newest from makemkv.com, kept current) and Tesseract with English, Swedish and Finnish data. An existing copy is used when `DISC_RIP_FFMPEG`, `DISC_RIP_MAKEMKV` or `DISC_RIP_TESSERACT` points at one, or it is in the usual program folders or on the path. MakeMKV needs a key: VID pushes its `MAKEMKV_KEY` (see the protocol), or enter it by hand in MakeMKV.

Other flags: `--uninstall [--remove-data]` removes the agent from the computer. Other variables: `DISC_RIP_TEMP` (rip folder), `DISC_RIP_NO_UPDATE=1`.

## Run

    DISC_RIP_VID=http://vid.example:3051 go run ./cmd/disc-rip-agent

A release build has the VID address baked in. `make windows` does it with the address from `.env.dev` (copy `.env.example`, the file is not in git):

    make windows

To install agents for two VIDs on one computer, build each with its own instance: `make windows INSTANCE=dev` (or `INSTANCE=` in `.env.dev`). The instance goes into the install folder, data folder, address (`vid-disc-agent-dev://`), shortcut and single-agent guard, so the installs do not touch each other. Each instance is built into its own folder, `build/<instance>` (`build/default` without one), holding `disc-rip-agent.exe`, `disc-rip-agent.version` and `setup-vid-disc-agent.exe`. Without an instance the names are the plain ones.

On the first start the agent makes an Ed25519 key in the user profile (`%AppData%\disc-rip-agent\agent.key`, with an instance `disc-rip-agent-<instance>`) and registers its public key with VID. It prints its fingerprint. In VID's "Disc ripping" page a logged in user compares that fingerprint and accepts the computer. To link a computer again after it was revoked, run `disc-rip-agent.exe --reset`: it deletes the key and exits, and the next start registers as a new agent.

## Protocol with VID

The agent only talks to the VID address it was built for. Its endpoints are under `/agent-api` and `/agent-ws`.

The usual life of one disc, with the numbered steps below in brackets:

```mermaid
sequenceDiagram
    participant A as Agent
    participant V as VID
    participant U as User (VID UI)

    A->>V: POST /agent-api/register (1)
    V-->>A: pending
    U->>V: compares fingerprint, accepts
    A->>V: POST /agent-api/register
    V-->>A: accepted

    A->>V: connect /agent-ws
    V->>A: challenge (nonce) (2)
    A->>V: auth (signature)
    V->>A: token (3)
    V->>A: makemkv_key (3b)
    A->>V: drives, items, space (4, 8, 11)

    Note over A,V: Disc inserted
    A->>V: drives (hasDisc, title)
    U->>V: scan
    V->>A: scan (6)
    A-->>V: scan_progress
    A->>V: scan_result (titles, streams)

    U->>V: choose titles, rip
    V->>A: rip (job, titles, needBytes) (7)
    loop each title
        A-->>V: rip_progress
        A->>V: rip_title_saved (probe)
        V->>A: convert (ffmpegArgs, subtitles) (9)
        A-->>V: convert_progress
        A->>V: convert_result
        A->>V: POST /agent-api/uploads (10)
        loop 8 MiB chunks
            A->>V: PUT /agent-api/uploads/id?offset=N
        end
    end
    A->>V: rip_result

    V->>A: item_filed (11)
    Note over A: deletes MKV, MP4, subtitles
    A->>V: items, space
```

1. `POST /agent-api/register` `{publicKey, name, version}` (public key: SPKI DER, base64) answers `{id, status}`. The id is the first 16 hex digits of the sha256 of the public key. A `pending` agent asks again every few seconds until `accepted`. `revoked` is final: the agent stops.
2. Connect `/agent-ws`. VID sends `{type:"challenge", nonce}` (32 bytes, base64). The agent answers `{type:"auth", id, signature, version}`: the Ed25519 signature (base64) over `"vid-agent-auth\n"` followed by the nonce bytes.
3. VID sends `{type:"token", token, expiresAt}` now and then. The token is the `Authorization: Bearer` of the agent's HTTP calls (`GET /agent-api/me` checks it).
3b. When VID has a MakeMKV key it sends `{type:"makemkv_key", key}` after the token. The agent writes it to `HKCU\Software\MakeMKV` value `app_Key` (REG_SZ) if it differs (Windows only) and logs `makemkv key updated`, never the key. When MakeMKV reports a bad or missing key (`MSG:5020`, `MSG:5021`) a scan or rip fails with `MakeMKV has no valid key: set a new MAKEMKV_KEY in VID`.
4. The agent sends `{type:"drives", drives:[{id:"E:", hasDisc, label?, title?}]}` when connected and whenever a drive or disc changes. `title` is the Blu-ray's own title from `BDMV/META/DL/bdmt_eng.xml`.
5. VID can send `{type:"eject", drive:"E:"}` and `{type:"close_tray", drive:"E:"}`. The agent acts only on a drive it found itself; a drive that cannot close its tray is only logged.
6. VID can send `{type:"scan", drive:"E:"}`. The agent runs `makemkvcon64 -r info` (the drive letter is turned into MakeMKV's disc number through its drive list) and answers `{type:"scan_result", drive, disc:{discType, name, titles:[{index, name, durationSeconds, sizeBytes, chapters, sourceFile, streams:[{type, language, codec, channels, size, frameRate}]}]}}`, or `{type:"scan_result", drive, error}`. A scan takes minutes on a Blu-ray. While it runs the agent sends `{type:"scan_progress", drive, percent, stage}` at most once a second (from MakeMKV's PRGV and PRGT/PRGC lines).
7. VID can send `{type:"rip", drive:"E:", job, titles:[0,2], needBytes}`. `job` is VID's job id (32 hex digits). The agent refuses when `ffprobe` is missing or the disk has less than `needBytes` + 1 GB free. Otherwise it runs `makemkvcon64 mkv` once per title, in that order, into `<temp>\<job>\title<N>\` (temp: `DISC_RIP_TEMP`, else `%LocalAppData%\disc-rip-agent\rips`, with an instance `disc-rip-agent-<instance>`) and sends `{type:"rip_progress", drive, title, percent?, stage}` (no `percent` while the agent opens the disc) at most once a second. When a title is complete the agent runs `ffprobe` on it, writes it to the manifest and sends `{type:"rip_title_saved", drive, job, title, sizeBytes, probe}`, so the conversion of that title can start while the next one is read. The rip ends with `{type:"rip_result", drive, files:[{title, sizeBytes}]}` or `{type:"rip_result", drive, error}`; the first failing title stops the rip, the titles saved before it are kept, the ones after it are `failed`. `{type:"rip_cancel", drive}` stops it and removes everything that rip saved (the result is still sent). A lost connection does not stop a rip: it goes on, and VID is told through the list below.
8. The agent keeps `manifest.json` in the temp folder: every title with its state (`ripping`, `ripped`, `converting`, `converted`, `failed`), its MKV and its ffprobe. Nothing is deleted when the agent starts or the link drops, except what is incomplete: a title that was being ripped when the agent stopped is `failed` and its folder is removed, and folders that no title points at are removed. The agent sends `{type:"items", items:[{job, title, state, sizeBytes?, outputBytes?, error?, probe?}]}` when it connects and whenever the manifest changes. VID takes the list as the truth about the files: titles it has no entry for are gone.
9. VID can send `{type:"convert", job, title, ffmpegArgs, subtitleTracks:[{suffix, ffmpegArgs}], pictureSubtitles:[{suffix, language, stream}], expected:{durationSeconds, audioTracks}}`. The agent makes `<temp>\<job>\title<N>\converted.mp4` from the MKV with its own FFmpeg: only `{input}` and `{output}` in `ffmpegArgs` are replaced, there is no shell, and a `suffix` must look like `.eng.vtt`. Text subtitle tracks become WebVTT files with the same base name. Picture subtitles (DVD) are decoded and read with Tesseract, one WebVTT file per language the agent has data for; the others are skipped. One conversion runs at a time, and it goes on when the link drops. The agent sends `{type:"convert_progress", job, title, percent, stage?, phase?, phases?, upload?}` (`phase` of `phases`: 1 is the MP4, then one per subtitle language that is read) at most once a second and ends with `{type:"convert_result", job, title, outputBytes?}` or with `error` (the MKV is kept and the title is `ripped` again). A conversion that was running when the agent stopped starts again from the MKV. `{type:"convert_cancel", job, title}` stops the running conversion. `{type:"item_reconvert", job, title}` deletes the MP4 and the subtitle files and keeps the MKV, because VID converts it again.
10. After a conversion the agent sends the files to VID, the subtitle files first and the MP4 last, with `POST /agent-api/uploads` `{job, title, kind:"mp4"|"subtitle", suffix?, sizeBytes, sha256}` (the SHA-256 of the whole file; the same request again finds the upload that was stopped and answers `{id, offset, complete}`), then `PUT /agent-api/uploads/<id>?offset=N` with 8 MiB chunks (`application/octet-stream`, bearer token). VID checks the hash as the bytes arrive; a mismatch removes the upload and the agent starts it again from zero. Network errors and 5xx answers are retried with a delay of 2 to 30 s; a refusal (`INVALID_STATE`, `NOT_FOUND`, `FILE_TOO_LARGE`, or `VALIDATION` other than a hash mismatch) ends that attempt, and the agent offers the item again after 10 s. Progress is sent as `convert_progress` with `upload:true` and the stage `Sending to VID`.
11. When VID has the item in its library it sends `{type:"item_filed", job, title}` and the agent deletes the MKV, MP4 and subtitle files; VID repeats it when the agent reports an item that is done. `{type:"item_remove", job, title}` (an item was discarded) deletes the files too, unless the title is ripping or converting. The agent also sends `{type:"space", usedBytes, freeBytes}` (its temp folder and the disk it is on) when it connects and when it changes.
12. Updates: `GET /agent-api/update` answers `{version, sha256, sizeBytes}` of the current build and `GET /agent-api/update/file` the exe (bearer token). The agent asks every 30 minutes. When the version differs it waits until it has no scan, rip, conversion or upload, downloads to `<exe>.new`, checks size and SHA-256, swaps the files (the old exe becomes `.old`) and starts the new one. `{type:"update"}` from VID makes it ask at once (it still waits for work to end); the agent reports `{type:"update_state", state:"current"|"waiting"|"downloading"|"failed", error?}`. `DISC_RIP_NO_UPDATE=1` turns it off.
13. `{type:"stop"}` ends the agent like Ctrl+C. It stays linked, so starting it again is enough.
14. Close code 4001 means revoked. Other closes are retried with a growing delay.
