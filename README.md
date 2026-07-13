# speech2text

Tiny Go HTTP service that converts speech to text and text to speech using Google's public speech endpoints. Built with [Gin](https://github.com/gin-gonic/gin), deployable to Vercel or Docker.

## API

### `GET /`

Plain-text quick usage guide.

### `POST /s2t` — speech to text

Upload audio as `multipart/form-data`, field `file`. Accepts mp3 (transcoded via ffmpeg) or 16 kHz mono FLAC (sent as-is).

| Query param | Default | Description |
|---|---|---|
| `lang` | `en-US` | Recognition language (BCP-47) |

```bash
curl -F "file=@speech.mp3" "http://localhost:8080/s2t?lang=en-US"
```

```json
{ "text": "hello my friend", "confidence": 0.968, "lang": "en-US" }
```

### `POST /t2s` — text to speech

JSON body, returns `audio/mpeg`.

| Field | Default | Description |
|---|---|---|
| `text` | required | Text to synthesize |
| `lang` | `en` | Voice language |

```bash
curl -X POST http://localhost:8080/t2s \
  -d '{"text":"hello world","lang":"en"}' -o out.mp3
```

## Running

### Local

Requires Go 1.25+ and `ffmpeg` on PATH.

```bash
go run .
```

### Docker

```bash
docker build -t speech2text .
docker run -p 8080:8080 speech2text
```

### Vercel

Deployed as a single Go serverless function (`api/index.go`); `vercel.json` rewrites all routes to it.

```bash
vercel deploy
```

> **Note:** Vercel's runtime has no ffmpeg, so `/s2t` only accepts FLAC there. Use Docker for full mp3 support.

## Configuration

| Env var | Default | Description |
|---|---|---|
| `SPEECH_API_KEY` | Google's public test key | Speech-to-text API key |
| `PORT` | `8080` | Listen port (local/Docker) |

## Project layout

```
api/index.go          Vercel serverless entrypoint
internal/handler/     HTTP routes
internal/speech/      Google speech-to-text / text-to-speech client
main.go               Local server entrypoint
```
