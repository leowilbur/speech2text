// Package speech converts audio to text and text to audio using Google's
// public speech endpoints.
package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
)

const (
	sttURL     = "https://www.google.com/speech-api/v2/recognize"
	ttsURL     = "https://translate.google.com/translate_tts"
	ttsMaxChar = 200 // Translate TTS rejects longer queries.
)

// Client talks to the speech endpoints. The zero value is not usable; use New.
type Client struct {
	http   *http.Client
	apiKey string
}

// New returns a Client using apiKey for speech-to-text.
func New(apiKey string) *Client {
	return &Client{http: http.DefaultClient, apiKey: apiKey}
}

// Result is a single speech-to-text transcription.
type Result struct {
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
}

// ToText transcribes audio in the given language (e.g. "en-US"). FLAC is sent
// as-is; anything else is transcoded via ffmpeg (unavailable on Vercel).
func (c *Client) ToText(ctx context.Context, audio []byte, lang string) (Result, error) {
	flac := audio
	if !bytes.HasPrefix(audio, []byte("fLaC")) {
		var err error
		if flac, err = mp3ToFLAC(ctx, audio); err != nil {
			return Result{}, err
		}
	}

	u := fmt.Sprintf("%s?output=json&lang=%s&key=%s", sttURL, url.QueryEscape(lang), c.apiKey)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(flac))
	req.Header.Set("Content-Type", "audio/x-flac; rate=16000")
	resp, err := c.http.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	// The endpoint streams several JSON lines; the one carrying an alternative wins.
	var out struct {
		Result []struct {
			Alternative []struct {
				Transcript string  `json:"transcript"`
				Confidence float64 `json:"confidence"`
			} `json:"alternative"`
		} `json:"result"`
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(body)), "\n") {
		if json.Unmarshal([]byte(line), &out) == nil && len(out.Result) > 0 && len(out.Result[0].Alternative) > 0 {
			alt := out.Result[0].Alternative[0]
			return Result{Text: alt.Transcript, Confidence: alt.Confidence}, nil
		}
	}
	return Result{}, nil
}

// ToAudio synthesizes text into mp3 audio in the given language (e.g. "en").
func (c *Client) ToAudio(ctx context.Context, text, lang string) ([]byte, error) {
	var mp3 bytes.Buffer
	for _, chunk := range chunk(text, ttsMaxChar) {
		u := fmt.Sprintf("%s?ie=UTF-8&client=tw-ob&tl=%s&q=%s", ttsURL, url.QueryEscape(lang), url.QueryEscape(chunk))
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		req.Header.Set("User-Agent", "Mozilla/5.0")
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("tts status %d", resp.StatusCode)
		}
		_, err = io.Copy(&mp3, resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	return mp3.Bytes(), nil
}

// mp3ToFLAC transcodes mp3 to 16 kHz mono FLAC via ffmpeg.
func mp3ToFLAC(ctx context.Context, mp3 []byte) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", "-i", "pipe:0", "-ar", "16000", "-ac", "1", "-f", "flac", "pipe:1")
	cmd.Stdin = bytes.NewReader(mp3)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, stderr.String())
	}
	return out.Bytes(), nil
}

// chunk splits text into pieces of at most size bytes, breaking on the last
// sentence/space boundary so each chunk stays readable.
func chunk(text string, size int) []string {
	var out []string
	for len(text) > size {
		cut := strings.LastIndexAny(text[:size], ".!?,; ")
		if cut <= 0 {
			cut = size
		}
		out = append(out, strings.TrimSpace(text[:cut]))
		text = text[cut:]
	}
	if s := strings.TrimSpace(text); s != "" {
		out = append(out, s)
	}
	return out
}
