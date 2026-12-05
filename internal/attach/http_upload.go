package attach

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type uploadJSONRequest struct {
	TaskID        string `json:"task_id"`
	TaskVersion   string `json:"task_version"`
	Uploader      string `json:"uploader"`
	Filename      string `json:"filename"`
	MediaType     string `json:"media_type"`
	ContentBase64 string `json:"content_base64"`
	Attempt       int    `json:"attempt"`
	RunID         string `json:"run_id"`
	Channel       string `json:"channel"`
	DelayMS       int64  `json:"delay_ms"`
	TimeoutMS     int64  `json:"timeout_ms"`
}

func (h *HTTPServer) uploadAttachment(writer http.ResponseWriter, request *http.Request) {
	input, err := parseUploadRequest(request)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	ctx := request.Context()
	output, err := h.service.Upload(ctx, input)
	if err != nil && output == nil {
		writeError(writer, request, err)
		return
	}
	if err != nil {
		status, code := mapServiceError(err)
		writeJSON(writer, status, map[string]any{"error": &HTTPError{Status: status, Code: code, Message: err.Error()}, "result": output})
		return
	}
	writeJSON(writer, http.StatusCreated, output)
}

func parseUploadRequest(request *http.Request) (UploadInput, error) {
	contentType := request.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := request.ParseMultipartForm(32 << 20); err != nil {
			return UploadInput{}, &HTTPError{Status: http.StatusBadRequest, Code: "invalid_multipart", Message: err.Error()}
		}
		file, header, err := request.FormFile("file")
		if err != nil {
			return UploadInput{}, &HTTPError{Status: http.StatusBadRequest, Code: "missing_file", Message: err.Error()}
		}
		defer file.Close()
		content, err := io.ReadAll(io.LimitReader(file, 64<<20))
		if err != nil {
			return UploadInput{}, &HTTPError{Status: http.StatusBadRequest, Code: "read_file_failed", Message: err.Error()}
		}
		mediaType := request.FormValue("media_type")
		if mediaType == "" && header != nil {
			mediaType = header.Header.Get("Content-Type")
		}
		timeoutMS, _ := strconv.ParseInt(request.FormValue("timeout_ms"), 10, 64)
		delayMS, _ := strconv.ParseInt(request.FormValue("delay_ms"), 10, 64)
		attempt, _ := strconv.Atoi(request.FormValue("attempt"))
		return UploadInput{
			TaskID:      request.FormValue("task_id"),
			TaskVersion: request.FormValue("task_version"),
			Uploader:    request.FormValue("uploader"),
			Filename:    firstNonEmpty(request.FormValue("filename"), header.Filename),
			MediaType:   mediaType,
			Content:     content,
			Attempt:     attempt,
			RunID:       request.FormValue("run_id"),
			Channel:     request.FormValue("channel"),
			DelayMS:     delayMS,
			Timeout:     durationFromMS(timeoutMS, 10*time.Second),
		}, nil
	}

	var dto uploadJSONRequest
	if err := json.NewDecoder(request.Body).Decode(&dto); err != nil {
		return UploadInput{}, &HTTPError{Status: http.StatusBadRequest, Code: "invalid_json", Message: err.Error()}
	}
	content, err := decodeBase64(dto.ContentBase64)
	if err != nil {
		return UploadInput{}, &HTTPError{Status: http.StatusBadRequest, Code: "invalid_content_base64", Message: err.Error()}
	}
	if dto.MediaType == "" {
		dto.MediaType = http.DetectContentType(content)
	}
	return UploadInput{
		TaskID:      dto.TaskID,
		TaskVersion: dto.TaskVersion,
		Uploader:    dto.Uploader,
		Filename:    dto.Filename,
		MediaType:   dto.MediaType,
		Content:     content,
		Attempt:     dto.Attempt,
		RunID:       dto.RunID,
		Channel:     dto.Channel,
		DelayMS:     dto.DelayMS,
		Timeout:     durationFromMS(dto.TimeoutMS, 10*time.Second),
	}, nil
}

func decodeBase64(value string) ([]byte, error) {
	if value == "" {
		return nil, nil
	}
	if content, err := base64.StdEncoding.DecodeString(value); err == nil {
		return content, nil
	}
	return base64.RawStdEncoding.DecodeString(value)
}

func durationFromMS(milliseconds int64, fallback time.Duration) time.Duration {
	if milliseconds <= 0 {
		return fallback
	}
	return time.Duration(milliseconds) * time.Millisecond
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (h *HTTPServer) readAttachmentContent(writer http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	content, copyRecord, err := h.service.ReadCanonicalContent(id)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeAttachmentContent(writer, copyRecord, content)
}

func (h *HTTPServer) readCopyContent(writer http.ResponseWriter, request *http.Request) {
	id := request.PathValue("id")
	content, copyRecord, err := h.service.ReadCopyContent(id)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeAttachmentContent(writer, copyRecord, content)
}

func writeAttachmentContent(writer http.ResponseWriter, copyRecord *Copy, content []byte) {
	mediaType := copyRecord.MediaType
	if mediaType == "" {
		mediaType = http.DetectContentType(content)
	}
	writer.Header().Set("Content-Type", mediaType)
	writer.Header().Set("X-Content-Hash", copyRecord.ContentHash)
	writer.Header().Set("X-Copy-ID", copyRecord.ID)
	writer.Header().Set("X-Stable-ID", copyRecord.StableID)
	if copyRecord.Filename != "" {
		writer.Header().Set("Content-Disposition", `attachment; filename="`+escapeFilename(copyRecord.Filename)+`"`)
	}
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write(content)
}

func escapeFilename(filename string) string {
	return strings.ReplaceAll(filename, `"`, "_")
}

func (h *HTTPServer) deleteCopy(writer http.ResponseWriter, request *http.Request) {
	copyID := request.PathValue("id")
	reason := request.URL.Query().Get("reason")
	record, copyRecord, err := h.service.DeleteCopy(copyID, reason)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"cleanup": record, "copy": copyRecord})
}

func (h *HTTPServer) reconcileCopy(writer http.ResponseWriter, request *http.Request) {
	copyID := request.PathValue("id")
	output, attachment, callback, err := h.service.ReconcileLateReceipt(request.Context(), copyID)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"record": output, "attachment": attachment, "callback": callback})
}

func (h *HTTPServer) cleanup(writer http.ResponseWriter, request *http.Request) {
	var input CleanupInput
	if request.Body != nil {
		decoder := json.NewDecoder(request.Body)
		if err := decoder.Decode(&input); err != nil && err.Error() != "EOF" {
			writeError(writer, request, &HTTPError{Status: http.StatusBadRequest, Code: "invalid_json", Message: err.Error()})
			return
		}
	}
	if dryRun := request.URL.Query().Get("dry_run"); dryRun == "true" || dryRun == "1" {
		input.DryRun = true
	}
	record, err := h.service.CleanupDuplicates(input)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, record)
}
