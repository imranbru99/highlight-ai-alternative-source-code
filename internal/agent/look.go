package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// Look sends one picture and one question to a model that accepts pictures. The model gets
// no tools, so its answer is text and nothing else.
func (m Model) Look(ctx context.Context, system, question, kind string, picture []byte) (string, error) {
	body := map[string]any{"model": m.Name, "messages": []any{
		map[string]any{"role": "system", "content": system},
		map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": question},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(picture)}},
		}},
	}}
	if m.Temperature != nil {
		body["temperature"] = *m.Temperature
	}
	if m.MaxTokens > 0 {
		body["max_tokens"] = m.MaxTokens
	}
	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	rq, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(m.Base, "/")+"/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", unreachable(err)
	}
	rq.Header.Set("Content-Type", "application/json")
	if m.Key != "" {
		rq.Header.Set("Authorization", "Bearer "+m.Key)
	}
	rs, err := Client(m.AllowPrivate, 3*time.Minute).Do(rq)
	if err != nil {
		return "", unreachable(err)
	}
	defer rs.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(rs.Body, 4<<20))
	if err != nil {
		return "", unreachable(err)
	}
	if rs.StatusCode != 200 {
		return "", refused(rs.StatusCode, raw)
	}
	var out struct{ Choices []struct{ Message Message } }
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return "", unreadable()
	}
	if s := strings.TrimSpace(out.Choices[0].Message.Content); s != "" {
		return s, nil
	}
	return "", &Failure{text: "the model returned an empty answer"}
}
