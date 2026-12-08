package document

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

const maxArchiveSize = 8 << 20
const maxDocumentXML = 4 << 20
const maxArchiveFiles = 256
const wordNamespace = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
const strictWordNamespace = "http://purl.oclc.org/ooxml/wordprocessingml/main"
const documentContentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"

func readZipXML(file *zip.File, limit int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(limit) {
		return nil, problem("unprocessable_entity", "Документ слишком сложный. Загрузите сокращённое резюме")
	}

	reader, err := file.Open()
	if err != nil {
		return nil, problem("unprocessable_entity", "Документ повреждён. Сохраните его заново как DOCX")
	}

	data, readErr := io.ReadAll(io.LimitReader(reader, limit+1))
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil || int64(len(data)) > limit {
		return nil, problem("unprocessable_entity", "Документ повреждён или слишком сложный. Сохраните сокращённую копию")
	}

	return data, nil
}

func openDOCX(reader io.ReaderAt, size int64) (*zip.File, error) {
	archive, err := zip.NewReader(reader, size)
	if err != nil {
		return nil, problem("unsupported_media_type", "Файл не является корректным DOCX")
	}

	if len(archive.File) > maxArchiveFiles {
		return nil, problem("unprocessable_entity", "В документе слишком много элементов. Сохраните упрощённую копию")
	}

	files := make(map[string]*zip.File)
	var expanded uint64

	for _, file := range archive.File {
		if _, exists := files[file.Name]; exists {
			return nil, problem("unsupported_media_type", "Файл не является корректным DOCX")
		}

		if file.UncompressedSize64 > maxArchiveSize-expanded {
			return nil, problem("unprocessable_entity", "Документ слишком большой после распаковки. Загрузите упрощённую копию")
		}

		expanded += file.UncompressedSize64
		files[file.Name] = file
	}

	document, types, rels := files["word/document.xml"], files["[Content_Types].xml"], files["_rels/.rels"]
	if document == nil || types == nil || rels == nil || files["word/vbaProject.bin"] != nil {
		return nil, problem("unsupported_media_type", "Загрузите DOCX без макросов; обычные ZIP-архивы не поддерживаются")
	}

	if document.UncompressedSize64 > maxDocumentXML {
		return nil, problem("unprocessable_entity", "Документ слишком сложный. Загрузите сокращённое резюме")
	}

	data, err := readZipXML(types, 64<<10)
	if err != nil {
		return nil, err
	}

	var contentTypes struct {
		XMLName xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/content-types Types"`
		Items   []struct {
			Part string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}

	if xml.Unmarshal(data, &contentTypes) != nil {
		return nil, problem("unsupported_media_type", "Не удалось определить структуру DOCX. Сохраните документ заново")
	}

	validType := false

	for _, item := range contentTypes.Items {
		if item.Part == "/word/document.xml" && item.Type == documentContentType {
			validType = true
		}
	}

	data, err = readZipXML(rels, 64<<10)
	if err != nil {
		return nil, err
	}

	var relationships struct {
		XMLName xml.Name `xml:"http://schemas.openxmlformats.org/package/2006/relationships Relationships"`
		Items   []struct {
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
			Mode   string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}

	if xml.Unmarshal(data, &relationships) != nil {
		return nil, problem("unsupported_media_type", "Не удалось определить структуру DOCX. Сохраните документ заново")
	}

	validTarget := false

	for _, item := range relationships.Items {
		if (item.Type == "http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" ||
			item.Type == "http://purl.oclc.org/ooxml/officeDocument/relationships/officeDocument") &&
			(item.Target == "word/document.xml" || item.Target == "/word/document.xml") && item.Mode != "External" {
			validTarget = true
		}
	}

	if !validType || !validTarget {
		return nil, problem("unsupported_media_type", "Файл не является поддерживаемым DOCX без макросов")
	}

	return document, nil
}

func extractDOCX(ctx context.Context, data []byte) (string, error) {
	file, err := openDOCX(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", err
	}

	xmlData, err := readZipXML(file, maxDocumentXML)
	if err != nil {
		return "", err
	}

	decoder := xml.NewDecoder(bytes.NewReader(xmlData))
	var text strings.Builder
	depth, bodyDepth, textDepth := 0, 0, 0
	root, closed := false, false

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}

		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return "", problem("unprocessable_entity", "DOCX повреждён. Откройте его в редакторе и сохраните заново")
		}

		switch value := token.(type) {
		case xml.StartElement:
			depth++
			word := value.Name.Space == wordNamespace || value.Name.Space == strictWordNamespace
			if depth == 1 {
				if root || closed || !word || value.Name.Local != "document" {
					return "", problem("unprocessable_entity", "В DOCX не найден основной текст документа")
				}

				root = true
			}

			if depth > 128 {
				return "", problem("unprocessable_entity", "Документ слишком сложный. Сохраните упрощённую копию")
			}

			if word && value.Name.Local == "body" && depth == 2 {
				bodyDepth = depth
			}

			if bodyDepth > 0 && word {
				switch value.Name.Local {
				case "t":
					textDepth = depth
				case "tab":
					text.WriteByte('\t')
				case "br", "cr":
					text.WriteByte('\n')
				}
			}

		case xml.CharData:
			if textDepth > 0 {
				text.Write(value)
			} else if depth == 0 && strings.TrimSpace(string(value)) != "" {
				return "", problem("unprocessable_entity", "DOCX повреждён. Сохраните документ заново")
			}

		case xml.EndElement:
			word := value.Name.Space == wordNamespace || value.Name.Space == strictWordNamespace
			if depth == textDepth {
				textDepth = 0
			}

			if bodyDepth > 0 && word && (value.Name.Local == "p" || value.Name.Local == "tr") {
				text.WriteByte('\n')
			}

			if depth == bodyDepth {
				bodyDepth = 0
			}

			depth--
			if depth == 0 {
				closed = true
			}
		}

		if text.Len() > MaxTextSize {
			return "", problem("unprocessable_entity", "В документе слишком много текста. Загрузите сокращённое резюме")
		}
	}

	if !root || !closed {
		return "", problem("unprocessable_entity", "В DOCX не найден основной текст документа")
	}

	return text.String(), nil
}
