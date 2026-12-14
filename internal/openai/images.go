package openai

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"agybridge/internal/acp"
)

func extractImages(body []byte, messages []chatMessage) ([]byte, []acp.Block, error) {
	var images []acp.Block
	changed := map[int]json.RawMessage{}
	for index, message := range messages {
		if message.Role != "user" || len(message.Content) == 0 || message.Content[0] != '[' {
			continue
		}
		var parts []json.RawMessage
		if json.Unmarshal(message.Content, &parts) != nil {
			continue
		}
		before := len(images)
		for pos, raw := range parts {
			var part struct {
				Type  string
				Image struct{ URL string } `json:"image_url"`
			}
			if json.Unmarshal(raw, &part) != nil || part.Type != "image_url" {
				continue
			}
			header, data, ok := strings.Cut(part.Image.URL, ",")
			mime := strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
			if !ok || header != "data:"+mime+";base64" || (mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" && mime != "image/gif") {
				return nil, nil, errors.New("image_url requires a Base64 data URL (JPEG, PNG, WebP or GIF)")
			}
			decoded, err := base64.StdEncoding.Strict().DecodeString(data)
			if err != nil || http.DetectContentType(decoded) != mime {
				return nil, nil, errors.New("invalid image data or MIME mismatch")
			}
			if len(images) >= 16 {
				return nil, nil, errors.New("at most 16 images per request")
			}
			images = append(images, acp.Block{"type": "image", "mimeType": mime, "data": base64.StdEncoding.EncodeToString(decoded)})
			parts[pos], _ = json.Marshal(acp.Block{"type": "text", "text": fmt.Sprintf("[Image %d]", len(images))})
		}
		if len(images) > before {
			messages[index].Content, _ = json.Marshal(parts)
			changed[index] = messages[index].Content
		}
	}
	if len(images) == 0 {
		return body, nil, nil
	}
	var root map[string]json.RawMessage
	var rows []map[string]json.RawMessage
	if json.Unmarshal(body, &root) != nil || json.Unmarshal(root["messages"], &rows) != nil || len(rows) != len(messages) {
		return nil, nil, errors.New("invalid messages")
	}
	for index, content := range changed {
		if rows[index] == nil {
			return nil, nil, errors.New("invalid image message")
		}
		rows[index]["content"] = content
	}
	root["messages"], _ = json.Marshal(rows)
	body, err := json.Marshal(root)
	return body, images, err
}
