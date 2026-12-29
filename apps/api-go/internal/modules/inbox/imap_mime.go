package inbox

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"path/filepath"
	"strings"
)

const (
	maxMIMEDepth      = 8
	maxMIMEPartBytes  = 10 << 20 // 10 MiB per part
	maxAttachmentCnt  = 20
)

var blockedIMAPAttachmentExts = map[string]bool{
	".html": true, ".htm": true, ".xhtml": true, ".svg": true,
	".js": true, ".mjs": true, ".cjs": true, ".jsx": true, ".ts": true, ".tsx": true,
	".xml": true, ".php": true, ".sh": true, ".bash": true, ".exe": true,
	".bat": true, ".cmd": true, ".com": true, ".scr": true, ".ps1": true,
}

// ParsedIMAPAttachment holds a decoded incoming email attachment ready for hardened persistence.
type ParsedIMAPAttachment struct {
	Filename    string
	ContentType string
	ContentID   string
	Data        []byte
}

// ParsedMIMEBody contains decoded body variants and safe attachments extracted from a raw RFC 5322 email.
type ParsedMIMEBody struct {
	BodyText    string
	BodyHTML    string
	Attachments []ParsedIMAPAttachment
}

func decodeMIMEMessage(msg *mail.Message) ParsedMIMEBody {
	var out ParsedMIMEBody
	if msg == nil || msg.Body == nil {
		return out
	}
	contentType := msg.Header.Get("Content-Type")
	transferEnc := msg.Header.Get("Content-Transfer-Encoding")
	disposition := msg.Header.Get("Content-Disposition")
	walkMIMEPart(contentType, transferEnc, disposition, msg.Header.Get("Content-ID"), msg.Body, 0, &out)
	out.BodyText = strings.TrimSpace(out.BodyText)
	out.BodyHTML = strings.TrimSpace(out.BodyHTML)
	return out
}

func walkMIMEPart(contentType, transferEnc, disposition, contentID string, r io.Reader, depth int, out *ParsedMIMEBody) {
	if depth > maxMIMEDepth || r == nil {
		return
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType == "" {
		mediaType = "text/plain"
		params = map[string]string{}
	}
	mediaType = strings.ToLower(mediaType)

	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return
		}
		mr := multipart.NewReader(r, boundary)
		for {
			part, pErr := mr.NextPart()
			if pErr != nil {
				break
			}
			walkMIMEPart(
				part.Header.Get("Content-Type"),
				part.Header.Get("Content-Transfer-Encoding"),
				part.Header.Get("Content-Disposition"),
				part.Header.Get("Content-ID"),
				part,
				depth+1,
				out,
			)
			_ = part.Close()
		}
		return
	}

	decoded, ok := decodeTransferBody(r, transferEnc)
	if !ok {
		return
	}

	filename := extractPartFilename(disposition, params)
	dispType, _, _ := mime.ParseMediaType(disposition)
	isAttachment := strings.EqualFold(dispType, "attachment") || (filename != "" && !strings.HasPrefix(mediaType, "text/"))
	if isAttachment {
		if filename == "" || len(out.Attachments) >= maxAttachmentCnt {
			return
		}
		safeName := filepath.Base(strings.TrimSpace(filename))
		ext := strings.ToLower(filepath.Ext(safeName))
		if safeName == "" || safeName == "." || blockedIMAPAttachmentExts[ext] {
			return
		}
		out.Attachments = append(out.Attachments, ParsedIMAPAttachment{
			Filename:    safeName,
			ContentType: mediaType,
			ContentID:   strings.Trim(strings.TrimSpace(contentID), "<>"),
			Data:        decoded,
		})
		return
	}

	switch mediaType {
	case "text/plain":
		if out.BodyText == "" {
			out.BodyText = string(decoded)
		} else {
			out.BodyText += "\n" + string(decoded)
		}
	case "text/html":
		if out.BodyHTML == "" {
			out.BodyHTML = string(decoded)
		} else {
			out.BodyHTML += "\n" + string(decoded)
		}
	}
}

func decodeTransferBody(r io.Reader, transferEnc string) ([]byte, bool) {
	var dec io.Reader = r
	switch strings.ToLower(strings.TrimSpace(transferEnc)) {
	case "base64":
		dec = base64.NewDecoder(base64.StdEncoding, stripWhitespaceReader{r: r})
	case "quoted-printable":
		dec = quotedprintable.NewReader(r)
	}
	limited := io.LimitReader(dec, maxMIMEPartBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil && len(data) == 0 {
		return nil, false
	}
	if len(data) > maxMIMEPartBytes {
		return nil, false
	}
	return data, true
}

func extractPartFilename(disposition string, ctParams map[string]string) string {
	if disposition != "" {
		if _, dParams, err := mime.ParseMediaType(disposition); err == nil {
			if name := dParams["filename"]; name != "" {
				return name
			}
		}
	}
	return ctParams["name"]
}

type stripWhitespaceReader struct {
	r io.Reader
}

func (s stripWhitespaceReader) Read(p []byte) (int, error) {
	buf := make([]byte, len(p))
	n, err := s.r.Read(buf)
	if n == 0 {
		return 0, err
	}
	filtered := bytes.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, buf[:n])
	copy(p, filtered)
	return len(filtered), err
}
