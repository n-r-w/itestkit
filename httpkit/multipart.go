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

// validate checks file specifications without running registered generators.
func (m Multipart) validate() error {
	for _, file := range m.Files {
		if err := file.validate(); err != nil {
			return fmt.Errorf("multipart file %q: %w", file.Filename, err)
		}
	}
	return nil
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

// validate checks the literal file metadata and source.
func (f MultipartFile) validate() error {
	if f.Field == "" || f.Filename == "" {
		return errors.New("file field and filename are required")
	}
	sources := 0
	if f.Text != nil {
		sources++
	}
	if f.Base64 != nil {
		sources++
	}
	if f.Generator != "" {
		sources++
	}
	if sources != 1 {
		return errors.New("exactly one of text, base64 or generator is required")
	}
	if err := validateMultipartMediaType(f.ContentType); err != nil {
		return err
	}
	if f.Base64 != nil {
		_, err := decodeFileBase64(*f.Base64)
		return err
	}
	return nil
}

// validateMultipartMediaType rejects an injected MIME header line in literal or generated metadata.
func validateMultipartMediaType(mediaType string) error {
	if strings.ContainsAny(mediaType, "\r\n") {
		return errors.New("multipart content type contains a line break")
	}
	return nil
}

// decodeFileBase64 checks and decodes a literal encoded part.
func decodeFileBase64(raw string) ([]byte, error) {
	content, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("decode file base64: %w", err)
	}
	return content, nil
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

// writeFile writes one decoded file part, validating any generated media type.
func (c config) writeFile(ctx context.Context, w *multipart.Writer, file MultipartFile) error {
	content, generatedType, err := c.fileContents(ctx, file)
	if err != nil {
		return err
	}
	mediaType := file.ContentType
	if mediaType == "" {
		if typeErr := validateMultipartMediaType(generatedType); typeErr != nil {
			return typeErr
		}
		mediaType = generatedType
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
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

// fileContents materializes the single decoded content source.
func (c config) fileContents(ctx context.Context, file MultipartFile) (content []byte, contentType string, err error) {
	switch {
	case file.Text != nil:
		return []byte(*file.Text), "", nil
	case file.Base64 != nil:
		content, err = decodeFileBase64(*file.Base64)
		return content, "", err
	default:
		generator := c.generators[file.Generator]
		if generator == nil {
			return nil, "", fmt.Errorf("unknown multipart generator %q", file.Generator)
		}
		return generator(ctx, file.Args)
	}
}
