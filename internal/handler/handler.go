// Package handler wires HTTP routes to the speech client.
package handler

import (
	"cmp"
	_ "embed"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"google-assistant-v2/internal/speech"
)

//go:embed index.html
var indexHTML []byte

// defaultAPIKey is Google's public speech-api test key; override with SPEECH_API_KEY.
const defaultAPIKey = "AIzaSyBOti4mM-6x9WDnZIjIeyEU21OpBXqWBgw"

const usage = `Speech API

POST /s2t?lang=en-US
  Speech to text. Upload audio as multipart/form-data, field "file" (mp3 or 16kHz mono flac).
  curl -F "file=@speech.mp3" "https://<host>/s2t?lang=en-US"
  -> {"text":"...","confidence":0.9,"lang":"en-US"}

GET /s2t/stream?lang=en-US&format=pcm
  Real-time speech to text over WebSocket (not available on Vercel).
  Send binary audio chunks (format "pcm" = 16kHz mono s16le, or "flac");
  receive JSON {"text":"...","final":false} interim results and
  {"text":"...","confidence":0.9,"final":true} finals. Send text "stop" or
  close the socket to finish.

POST /t2s
  Text to speech. JSON body {"text":"...","lang":"en"}, returns mp3 audio.
  curl -X POST "https://<host>/t2s" -d '{"text":"hello world","lang":"en"}' -o out.mp3
`

// Router builds the gin engine with all routes, shared by local main and Vercel.
func Router() *gin.Engine {
	client := speech.New(cmp.Or(os.Getenv("SPEECH_API_KEY"), defaultAPIKey))
	r := gin.Default()
	New(client).Register(r)
	return r
}

// Handler serves the speech-to-text and text-to-speech endpoints.
type Handler struct {
	speech *speech.Client
}

// New returns a Handler backed by the given speech client.
func New(s *speech.Client) *Handler {
	return &Handler{speech: s}
}

// Register mounts the routes on r.
func (h *Handler) Register(r gin.IRouter) {
	r.GET("/", func(c *gin.Context) { c.Data(http.StatusOK, "text/html; charset=utf-8", indexHTML) })
	r.GET("/help", func(c *gin.Context) { c.String(http.StatusOK, usage) })
	r.POST("/s2t", h.speechToText)
	r.GET("/s2t/stream", h.streamSpeechToText)
	r.POST("/t2s", h.textToSpeech)
}

// speechToText transcribes an uploaded mp3 file.
func (h *Handler) speechToText(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing file field"})
		return
	}
	f, err := file.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer f.Close()
	mp3, err := io.ReadAll(f)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	lang := c.DefaultQuery("lang", "en-US")
	res, err := h.speech.ToText(c.Request.Context(), mp3, lang)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": res.Text, "confidence": res.Confidence, "lang": lang})
}

var upgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

// streamSpeechToText transcribes audio streamed over a WebSocket in real time.
func (h *Handler) streamSpeechToText(c *gin.Context) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	mime := "audio/l16; rate=16000"
	if c.Query("format") == "flac" {
		mime = "audio/x-flac; rate=16000"
	}

	// Relay incoming binary frames into the upstream request body; "stop" or
	// a closed socket ends the audio and lets Google flush the final result.
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		for {
			typ, data, err := conn.ReadMessage()
			if err != nil || (typ == websocket.TextMessage && string(data) == "stop") {
				return
			}
			if typ == websocket.BinaryMessage {
				if _, err := pw.Write(data); err != nil {
					return
				}
			}
		}
	}()

	lang := c.DefaultQuery("lang", "en-US")
	err = h.speech.StreamToText(c.Request.Context(), pr, lang, mime, func(res speech.Result, final bool) {
		msg := gin.H{"text": res.Text, "final": final}
		if final {
			msg["confidence"] = res.Confidence
		}
		conn.WriteJSON(msg)
	})
	if err != nil {
		conn.WriteJSON(gin.H{"error": err.Error()})
	}
	conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
}

// textToSpeech synthesizes JSON {text, lang} into an mp3 response.
func (h *Handler) textToSpeech(c *gin.Context) {
	var body struct {
		Text string `json:"text"`
		Lang string `json:"lang"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || strings.TrimSpace(body.Text) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing text"})
		return
	}
	if body.Lang == "" {
		body.Lang = "en"
	}
	mp3, err := h.speech.ToAudio(c.Request.Context(), body.Text, body.Lang)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Data(http.StatusOK, "audio/mpeg", mp3)
}
