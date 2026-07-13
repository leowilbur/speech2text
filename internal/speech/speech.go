// Package speech converts audio to text and text to audio using Google's
// public speech endpoints.
package speech

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"

	"github.com/hajimehoshi/go-mp3"
)

const (
	sttURL     = "https://www.google.com/speech-api/v2/recognize"
	fdURL      = "https://www.google.com/speech-api/full-duplex/v1"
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
// as-is; anything else is decoded as mp3 in pure Go.
func (c *Client) ToText(ctx context.Context, audio []byte, lang string) (Result, error) {
	body, mime := audio, "audio/x-flac; rate=16000"
	if !bytes.HasPrefix(audio, []byte("fLaC")) {
		pcm, rate, err := mp3ToPCM(audio)
		if err != nil {
			return Result{}, err
		}
		body, mime = pcm, fmt.Sprintf("audio/l16; rate=%d", rate)
	}

	u := fmt.Sprintf("%s?output=json&lang=%s&key=%s", sttURL, url.QueryEscape(lang), c.apiKey)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	req.Header.Set("Content-Type", mime)
	resp, err := c.http.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)

	// The endpoint streams several JSON lines; the one carrying an alternative wins.
	var out struct {
		Result []struct {
			Alternative []struct {
				Transcript string  `json:"transcript"`
				Confidence float64 `json:"confidence"`
			} `json:"alternative"`
		} `json:"result"`
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		if json.Unmarshal([]byte(line), &out) == nil && len(out.Result) > 0 && len(out.Result[0].Alternative) > 0 {
			alt := out.Result[0].Alternative[0]
			return Result{Text: alt.Transcript, Confidence: alt.Confidence}, nil
		}
	}
	return Result{}, nil
}

// StreamToText streams audio from r to Google's full-duplex endpoint and
// calls emit for every interim/final transcription. mime describes the audio
// (e.g. "audio/l16; rate=16000"). It returns when r is exhausted and all
// results are delivered, or on ctx cancellation.
func (c *Client) StreamToText(ctx context.Context, r io.Reader, lang, mime string, emit func(Result, bool)) error {
	pair := fmt.Sprintf("%016x", rand.Uint64())

	// The up request must be in flight when down is answered, or Google
	// rejects the pair with 400; start it first.
	upErr := make(chan error, 1)
	go func() {
		u := fmt.Sprintf("%s/up?key=%s&pair=%s&output=json&interim&lang=%s", fdURL, c.apiKey, pair, url.QueryEscape(lang))
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, u, r)
		req.Header.Set("Content-Type", mime)
		resp, err := c.http.Do(req)
		if err != nil {
			upErr <- err
			return
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("up status %d", resp.StatusCode)
		}
		upErr <- err
	}()

	down, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/down?pair=%s", fdURL, pair), nil)
	resp, err := c.http.Do(down)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("down status %d", resp.StatusCode)
	}

	var msg struct {
		Result []struct {
			Alternative []struct {
				Transcript string  `json:"transcript"`
				Confidence float64 `json:"confidence"`
			} `json:"alternative"`
			Final bool `json:"final"`
		} `json:"result"`
	}
	for sc := bufio.NewScanner(resp.Body); sc.Scan(); {
		if json.Unmarshal(sc.Bytes(), &msg) != nil || len(msg.Result) == 0 || len(msg.Result[0].Alternative) == 0 {
			continue
		}
		var text strings.Builder
		for _, res := range msg.Result {
			if len(res.Alternative) > 0 {
				text.WriteString(res.Alternative[0].Transcript)
			}
		}
		emit(Result{Text: text.String(), Confidence: msg.Result[0].Alternative[0].Confidence}, msg.Result[0].Final)
	}
	return <-upErr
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

// mp3ToPCM decodes mp3 into 16-bit mono PCM and its sample rate. go-mp3
// always outputs 16-bit stereo, so the two channels are averaged down.
func mp3ToPCM(data []byte) ([]byte, int, error) {
	dec, err := mp3.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return nil, 0, fmt.Errorf("mp3 decode: %w", err)
	}
	stereo, err := io.ReadAll(dec)
	if err != nil {
		return nil, 0, fmt.Errorf("mp3 decode: %w", err)
	}
	mono := make([]byte, 0, len(stereo)/2)
	for i := 0; i+3 < len(stereo); i += 4 {
		l := int16(binary.LittleEndian.Uint16(stereo[i:]))
		r := int16(binary.LittleEndian.Uint16(stereo[i+2:]))
		mono = binary.LittleEndian.AppendUint16(mono, uint16((int(l)+int(r))/2))
	}
	return mono, dec.SampleRate(), nil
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
