# Protocol between phone and PC

HTTP/1.1 or HTTP/2 over TLS, port 53530 unless changed. Bodies are JSON unless noted. Unknown fields are ignored.

## Pairing

The QR code contains JSON:

| Field | Meaning |
|---|---|
| `v` | Version of this format, 1 |
| `id` | ID of the PC, stays the same |
| `name` | Name of the PC |
| `hosts` | Its IP addresses and names, best first |
| `port` | Port |
| `token` | Secret for introducing a phone |
| `fp` | SHA-256 of the certificate (DER), in hex |

The phone accepts exactly the certificate with this hash and ignores names and dates in it.

Every request carries `Authorization: Bearer <secret>`. With the secret from the QR code, only `/v1/ping` and `/v1/pair` work, and only while the code is on the screen or was within the last three minutes. All other requests need the secret that `/v1/pair` returns.

## Requests

| Request | Body | Answer |
|---|---|---|
| `POST /v1/pair` | `{id, name}`; `id` is chosen by the phone, 8 to 64 letters, digits and hyphens, and stays the same | `{token}`; the same again if repeated. A paired phone can only repeat its own pairing |
| `POST /v1/unpair` | | `{}` |
| `GET /v1/ping` | | `{id, name, hosts, free, waiting, records, textsWaiting}`; `free` is in bytes, `waiting` lists files as below without `sha256`. When `records` is no longer the same text, the folder has changed, and the phone asks `/v1/known` again. `textsWaiting` is the number of texts for this phone |
| `POST /v1/known` | `{keys}` | `{known}`: those already received |
| `POST /v1/stored` | `{keys}` | `{stored}`: an object with the size in bytes of each of those files that is still in its place, unchanged in size. Asked before the phone deletes its own copy |
| `POST /v1/begin` | item, see below | `{done, offset, parallel}`; continue at `offset`, or skip the file if `done`. Up to `parallel` chunks may be on their way at once; without it, one |
| `PUT /v1/data/{key}?offset=n` | up to 16 MiB of raw data, its SHA-256 in the header `X-Sha256` | `{offset}` after this chunk. A chunk that arrives before the one in front of it waits up to 10 seconds for it |
| `POST /v1/finish/{key}` | `{sha256}` of the whole file | `{path}` |
| `GET /v1/outbox` | | `{files}`: a list of `{id, name, size, sha256}` waiting for this phone |
| `GET /v1/outbox/{name}` | | the file; supports `Range` |
| `POST /v1/received` | `{id}` from the list | `{}` |
| `POST /v1/text` | `{id, text}`: a text or link, up to 100,000 bytes of UTF-8; `id` is chosen by the phone, 8 to 64 letters, digits and hyphens, and the same on every attempt | `{}` |
| `GET /v1/texts` | | `{texts}`: a list of `{id, text, at}` waiting for this phone, the oldest first; `at` is Unix time in milliseconds |
| `POST /v1/texts/received` | `{ids}` from the list | `{}` |

An item is `{key, name, size, created, folder, kind, auto, again}`:

- `key`: 64 hexadecimal digits that identify the file, the same on every attempt
- `created`: Unix time in milliseconds, 0 if unknown
- `folder`: `YYYY-MM` for photos, otherwise empty
- `kind`: `photo` for the photo library or `file` for a file chosen by hand
- `auto`: `true` if an automatic backup sends it. The PC then shows no notification. May be missing
- `again`: `true` for a photo that the user picked in another app. May be missing. Such a photo, and any `file`, is taken again if it was deleted on the PC. If it is still there, the answer is `done`, and the window lists it as just received

A phone counts as online for 15 seconds after a request, so an open app sends `/v1/ping` every few seconds. Files and texts wait for the phone they were sent to until it asks, a file for up to 7 days.

A PC without the requests for texts answers them with 404 and sends no `textsWaiting`.

## Errors

An error has a status and a body `{error, offset, detail}`. `detail` is for logs only.

| Status | `error` | What the phone does |
|---|---|---|
| 400 | `bad` | Reports the file as failed |
| 401 | `auth` | Asks the user to pair again |
| 404 | `unknown` | Starts the file over with `/v1/begin` |
| 409 | `offset` | Continues at `offset` |
| 422 | `chunk` | Sends the chunk again |
| 422 | `checksum` | Starts the file over; the PC has discarded it |
| 500 | `io` | Reports the file as failed |
| 507 | `space` | Tells the user that the disk is full |

All requests can be repeated safely.
