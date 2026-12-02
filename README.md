# disc-rip-agent

A small program for a Windows computer with a disc drive. It does the disc work for one VID server: it finds discs, rips them, converts and uploads the result. VID decides everything else (what the disc is, naming, which jobs to run) and has all the UI. The agent has no UI beyond a console window.

Specific to VID on purpose: it is not a general ripping tool.

## Status

Steps 4, 5 and 7 of the plan: link with VID, report optical drives and discs, eject, scan a disc, rip titles to MKV files. Convert and upload come later.

Scanning and ripping need MakeMKV. The agent looks for `makemkvcon64.exe` in `C:\Program Files (x86)\MakeMKV` and `C:\Program Files\MakeMKV`, then on the path. `DISC_RIP_MAKEMKV` points at another copy.

## Run

    DISC_RIP_VID=http://vid.example:3051 go run ./cmd/disc-rip-agent

A release build has the VID address baked in. `make windows` does it with the address from `.env.dev` (copy `.env.example`, the file is not in git):

    make windows

The same by hand:

    GOOS=windows go build -ldflags "-X main.version=1.0.0 -X main.vidAddress=http://vid.example:3051" -o disc-rip-agent.exe ./cmd/disc-rip-agent

On the first start the agent makes an Ed25519 key in the user profile (`%AppData%\disc-rip-agent\agent.key`) and registers its public key with VID. It prints its fingerprint. In VID's "Disc ripping" page an admin compares that fingerprint and accepts the computer. To link a computer again after it was revoked, run `disc-rip-agent.exe --reset`: it deletes the key and exits, and the next start registers as a new agent.

## Protocol with VID

The agent only talks to the VID address it was built for. Its endpoints are under `/agent-api` and `/agent-ws`.

1. `POST /agent-api/register` `{publicKey, name, version}` (public key: SPKI DER, base64) answers `{id, status}`. The id is the first 16 hex digits of the sha256 of the public key. A `pending` agent asks again every few seconds until `accepted`. `revoked` is final: the agent stops.
2. Connect `/agent-ws`. VID sends `{type:"challenge", nonce}` (32 bytes, base64). The agent answers `{type:"auth", id, signature, version}`: the Ed25519 signature (base64) over `"vid-agent-auth\n"` followed by the nonce bytes.
3. VID sends `{type:"token", token, expiresAt}` now and then. The token is the `Authorization: Bearer` of the agent's HTTP calls (`GET /agent-api/me` checks it).
4. The agent sends `{type:"drives", drives:[{id:"E:", hasDisc, label?, title?}]}` when connected and whenever a drive or disc changes. `title` is the Blu-ray's own title from `BDMV/META/DL/bdmt_eng.xml`.
5. VID can send `{type:"eject", drive:"E:"}`. The agent opens only a drive it found itself.
6. VID can send `{type:"scan", drive:"E:"}`. The agent runs `makemkvcon64 -r info` (the drive letter is turned into MakeMKV's disc number through its drive list) and answers `{type:"scan_result", drive, disc:{discType, name, titles:[{index, name, durationSeconds, sizeBytes, chapters, sourceFile, streams:[{type, language, codec, channels, size, frameRate}]}]}}`, or `{type:"scan_result", drive, error}`. A scan takes minutes on a Blu-ray. While it runs the agent sends `{type:"scan_progress", drive, percent, stage}` at most once a second (from MakeMKV's PRGV and PRGT/PRGC lines).
7. VID can send `{type:"rip", drive:"E:", titles:[0,2]}`. The agent runs `makemkvcon64 mkv` once per title, in that order, into `<temp>\<drive letter>\title<N>\` (temp: `DISC_RIP_TEMP`, else `%LocalAppData%\disc-rip-agent\rips`) and sends `{type:"rip_progress", drive, title, percent, stage}` at most once a second. It ends with `{type:"rip_result", drive, files:[{title, sizeBytes}]}` or `{type:"rip_result", drive, error}`; the first failing title stops the rip and nothing of a failed rip is kept. `{type:"rip_cancel", drive}` stops it (the result is still sent). A lost connection stops a running rip too. The temp folder is emptied when the agent starts.
8. Close code 4001 means revoked. Other closes are retried with a growing delay.
