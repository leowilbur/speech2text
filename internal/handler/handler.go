// Package handler wires HTTP routes to the speech client.
package handler

import (
	"cmp"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"google-assistant-v2/internal/speech"
)

// defaultAPIKey is Google's public speech-api test key; override with SPEECH_API_KEY.
const defaultAPIKey = "AIzaSyBOti4mM-6x9WDnZIjIeyEU21OpBXqWBgw"

const usage = `Speech API

POST /s2t?lang=en-US
  Speech to text. Upload audio as multipart/form-data, field "file" (mp3, or 16kHz mono flac).
  curl -F "file=@speech.mp3" "https://<host>/s2t?lang=en-US"
  -> {"text":"...","confidence":0.9,"lang":"en-US"}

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
	r.GET("/", func(c *gin.Context) { c.String(http.StatusOK, usage) })
	r.POST("/s2t", h.speechToText)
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
