# speech2text

Tiny Go HTTP service that converts speech to text and text to speech using Google's public speech endpoints. Built with [Gin](https://github.com/gin-gonic/gin), deployable to Vercel or Docker.

## API

### `GET /`

Plain-text quick usage guide.

### `POST /s2t` — speech to text

Upload audio as `multipart/form-data`, field `file`. Accepts mp3 (decoded in pure Go, any sample rate) or 16 kHz mono FLAC (sent as-is).

| Query param | Default | Description |
|---|---|---|
| `lang` | `en-US` | Recognition language (BCP-47) |

```bash
curl -F "file=@speech.mp3" "http://localhost:8080/s2t?lang=en-US"
```

```json
{ "text": "hello my friend", "confidence": 0.968, "lang": "en-US" }
```

### `GET /s2t/stream` — real-time speech to text (WebSocket)

Connect via WebSocket, send binary audio chunks, receive JSON transcriptions as you speak — interim results while audio streams, then a final one with confidence. Close the socket (or send text `"stop"`) to finish. Not available on Vercel (serverless has no WebSocket support); use local/Docker.

| Query param | Default | Description |
|---|---|---|
| `lang` | `en-US` | Recognition language (BCP-47) |
| `format` | `pcm` | `pcm` = raw 16 kHz mono s16le, or `flac` |

```js
const ws = new WebSocket("ws://localhost:8080/s2t/stream?lang=en-US");
ws.onmessage = (e) => console.log(e.data);
// {"text":"hello","final":false}
// {"text":"hello my friend","final":false}
// {"text":"hello my friend","confidence":0.968,"final":true}
ws.send(pcmChunk); // keep sending 16kHz mono s16le chunks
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

Requires Go 1.25+.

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

> **Note:** `/s2t/stream` (WebSocket) does not work on Vercel; serverless functions have no WebSocket support.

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
