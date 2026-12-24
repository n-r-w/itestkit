package httpkit

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"mime"
	"mime/multipart"
	"net/textproto"
	"slices"
	"strings"
)

// Multipart describes the parts of a multipart form.
type Multipart struct {
	// Fields supplies text form fields.
	Fields map[string]string `json:"fields"`
	// Files supplies file parts in fixture order.
	Files []MultipartFile `json:"files"`
}

// MultipartFile describes one upload with exactly one content source.
type MultipartFile struct {
	// Field is the form field name.
	Field string `json:"field"`
	// Filename is the transmitted filename.
	Filename string `json:"filename"`
	// ContentType overrides the file's default media type.
	ContentType string `json:"content_type"`
	// Text supplies literal content.
	Text *string `json:"text"`
	// Base64 supplies base64-encoded content.
	Base64 *string `json:"base64"`
	// Generator names a registered content factory.
	Generator string `json:"generator"`
	// Args is passed to the named generator.
	Args jsontext.Value `json:"args"`
}

// buildMultipart materializes the complete entity once so signing sees its final boundary.
func (c config) buildMultipart(ctx context.Context, spec *Multipart) (content []byte, contentType string, err error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, name := range slices.Sorted(maps.Keys(spec.Fields)) {
		if writeErr := writer.WriteField(name, spec.Fields[name]); writeErr != nil {
			return nil, "", fmt.Errorf("write multipart field %q: %w", name, writeErr)
		}
	}
	for _, file := range spec.Files {
		if fileErr := c.writeFile(ctx, writer, file); fileErr != nil {
			return nil, "", fmt.Errorf("multipart file %q: %w", file.Filename, fileErr)
		}
	}
	if closeErr := writer.Close(); closeErr != nil {
		return nil, "", fmt.Errorf("finish multipart entity: %w", closeErr)
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}

// writeFile validates and writes one complete multipart file part.
func (c config) writeFile(ctx context.Context, w *multipart.Writer, file MultipartFile) error {
	if file.Field == "" || file.Filename == "" {
		return errors.New("file field and filename are required")
	}
	content, generatedType, err := c.fileContents(ctx, file)
	if err != nil {
		return err
	}
	mediaType := file.ContentType
	if mediaType == "" {
		mediaType = generatedType
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	if strings.ContainsAny(mediaType, "\r\n") {
		return errors.New("multipart content type contains a line break")
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Type", mediaType)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{
		"name": file.Field, "filename": file.Filename,
	}))
	part, err := w.CreatePart(header)
	if err != nil {
		return fmt.Errorf("create file part: %w", err)
	}
	if _, err = part.Write(content); err != nil {
		return fmt.Errorf("write file part: %w", err)
	}
	return nil
}

// fileContents resolves exactly one fixture-selected content source.
func (c config) fileContents(ctx context.Context, file MultipartFile) (content []byte, contentType string, err error) {
	switch {
	case file.Text != nil && file.Base64 == nil && file.Generator == "":
		return []byte(*file.Text), "", nil
	case file.Base64 != nil && file.Text == nil && file.Generator == "":
		content, err = base64.StdEncoding.DecodeString(*file.Base64)
		if err != nil {
			return nil, "", fmt.Errorf("decode file base64: %w", err)
		}
		return content, "", nil
	case file.Generator != "" && file.Text == nil && file.Base64 == nil:
		generator := c.generators[file.Generator]
		if generator == nil {
			return nil, "", fmt.Errorf("unknown multipart generator %q", file.Generator)
		}
		return generator(ctx, file.Args)
	default:
		return nil, "", errors.New("exactly one of text, base64 or generator is required")
	}
}
