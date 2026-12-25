package ics

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-basic/uuid"
)

const userAgent = "Mozilla/5.0 (compatible; OpenApi/4.0; +https://api.jlqwer.com/api/about)"

var urlSet = []string{
	"api.jlqwer.com",
	"node0.api.jlqwer.com",
	"node1.api.jlqwer.com",
}

func sha256Encode(src string) string {
	m := sha256.New()
	m.Write([]byte(src))
	res := hex.EncodeToString(m.Sum(nil))
	return res
}

func postJson(url string, postJsonStr string) ([]byte, error) {
	client := &http.Client{}
	body := io.NopCloser(strings.NewReader(postJsonStr))
	req, err := http.NewRequest("POST", url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return []byte(""), err
	}
	defer resp.Body.Close()
	result, err := io.ReadAll(resp.Body)
	return result, err
}

type errorInfo struct {
	Code int
	Msg  string
}

type apiParam struct {
	AppId     int    `json:"appid"`
	SecretId  string `json:"appkey"`
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
	Sign      string `json:"sign"`
	Data      string `json:"data"`
}

func isAppInitialized() bool {
	return app.AppId != 0 && app.SecretId != "" && app.SecretKey != ""
}

func newApiParam(dataStr string) apiParam {
	var param = apiParam{
		AppId:     app.AppId,
		SecretId:  app.SecretId,
		Timestamp: time.Now().Unix(),
		Nonce:     uuid.New(),
		Data:      dataStr,
	}
	param.Sign = sha256Encode(fmt.Sprintf("%s%d%s%s", param.Data, param.Timestamp, param.Nonce, app.SecretKey))
	return param
}

func RequestApi(url string, postData interface{}) ([]byte, error) {
	if !isAppInitialized() {
		info := errorInfo{
			Code: 1005,
			Msg:  "Request parameter error",
		}
		return json.Marshal(info)
	}
	dataStr, _ := json.Marshal(postData)
	param := newApiParam(string(dataStr))
	paramJson, err := json.Marshal(param)
	if err != nil {
		return nil, err
	}

	var result []byte
	for _, apiUrl := range urlSet {
		result, err = postJson(fmt.Sprintf("https://%s%s", apiUrl, url), string(paramJson))
		if err == nil {
			return result, nil
		}
	}

	return result, err
}

// RequestMultipartApi 提交带签名的 multipart/form-data 请求。
// filePath 为空时仅提交表单字段；progress 可为 nil。
func RequestMultipartApi(url string, postData interface{}, filePath string, progress func(current, total int64)) ([]byte, error) {
	if !isAppInitialized() {
		info := errorInfo{
			Code: 1005,
			Msg:  "Request parameter error",
		}
		return json.Marshal(info)
	}

	var fileInfo os.FileInfo
	var err error
	if filePath != "" {
		fileInfo, err = os.Stat(filePath)
		if err != nil {
			return nil, err
		}
	}

	dataStr, _ := json.Marshal(postData)
	param := newApiParam(string(dataStr))

	var result []byte
	for _, apiUrl := range urlSet {
		result, err = postMultipart(fmt.Sprintf("https://%s%s", apiUrl, url), param, filePath, fileInfo, progress)
		if err == nil {
			return result, nil
		}
	}

	return result, err
}

func postMultipart(url string, param apiParam, filePath string, fileInfo os.FileInfo, progress func(current, total int64)) ([]byte, error) {
	bodyReader, bodyWriter := io.Pipe()
	writer := multipart.NewWriter(bodyWriter)
	contentType := writer.FormDataContentType()

	go func() {
		defer bodyWriter.Close()

		fields := []struct {
			key   string
			value string
		}{
			{"appid", strconv.Itoa(param.AppId)},
			{"appkey", param.SecretId},
			{"data", param.Data},
			{"timestamp", strconv.FormatInt(param.Timestamp, 10)},
			{"nonce", param.Nonce},
			{"sign", param.Sign},
		}
		for _, field := range fields {
			if err := writer.WriteField(field.key, field.value); err != nil {
				_ = bodyWriter.CloseWithError(err)
				return
			}
		}

		if filePath != "" {
			file, err := os.Open(filePath)
			if err != nil {
				_ = bodyWriter.CloseWithError(err)
				return
			}
			defer file.Close()

			part, err := writer.CreateFormFile("file", fileInfo.Name())
			if err != nil {
				_ = bodyWriter.CloseWithError(err)
				return
			}

			total := fileInfo.Size()
			if progress != nil {
				progress(0, total)
			}
			buf := make([]byte, 32*1024)
			var uploaded int64
			for {
				n, readErr := file.Read(buf)
				if n > 0 {
					if _, writeErr := part.Write(buf[:n]); writeErr != nil {
						_ = bodyWriter.CloseWithError(writeErr)
						return
					}
					uploaded += int64(n)
					if progress != nil {
						progress(uploaded, total)
					}
				}
				if readErr != nil {
					if readErr == io.EOF {
						break
					}
					_ = bodyWriter.CloseWithError(readErr)
					return
				}
			}
		}

		if err := writer.Close(); err != nil {
			_ = bodyWriter.CloseWithError(err)
		}
	}()

	req, err := http.NewRequest("POST", url, bodyReader)
	if err != nil {
		_ = bodyReader.Close()
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", userAgent)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		_ = bodyReader.Close()
		return nil, err
	}
	defer resp.Body.Close()

	result, err := io.ReadAll(resp.Body)
	_ = bodyReader.Close()
	return result, err
}
