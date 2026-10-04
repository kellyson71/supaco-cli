package ai

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/kellyson71/supaco-cli/internal/api"
)

var (
	driveFileIDRegex = regexp.MustCompile(`/file/d/([a-zA-Z0-9_-]+)`)
	driveOpenIDRegex = regexp.MustCompile(`[?&]id=([a-zA-Z0-9_-]+)`)
)

func ExtractDriveID(rawURL string) string {
	if m := driveFileIDRegex.FindStringSubmatch(rawURL); len(m) > 1 {
		return m[1]
	}
	if m := driveOpenIDRegex.FindStringSubmatch(rawURL); len(m) > 1 {
		return m[1]
	}
	return ""
}

var (
	ErrScopeDriveRequired = fmt.Errorf("requer escopo drive.readonly (execute 'supaco google login')")
)

type DownloadResult struct {
	Title    string
	FileName string
	Path     string
	Success  bool
	Error    error
}

func sanitizeFileName(name string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return strings.TrimSpace(r.Replace(name))
}

func downloadDirectURL(client *http.Client, url, destPath string) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download retornou HTTP %d", resp.StatusCode)
	}
	out, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, resp.Body)
	return err
}

func downloadDriveFile(client *http.Client, fileID, token, destPath string) error {
	// 1. Se temos token, tenta a API do Drive
	if token != "" {
		req, err := http.NewRequest("GET", "https://www.googleapis.com/drive/v3/files/"+fileID+"?alt=media&supportsAllDrives=true", nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				if resp.StatusCode == 200 {
					out, err := os.Create(destPath)
					if err != nil {
						return err
					}
					defer out.Close()
					_, err = io.Copy(out, resp.Body)
					return err
				}

				bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
				bodyStr := string(bodyBytes)

				// Para Google Docs que exigem /export (ex: Docs, Sheets, Slides)
				if resp.StatusCode == 400 || (resp.StatusCode == 403 && strings.Contains(bodyStr, "cannot be downloaded")) {
					reqExp, _ := http.NewRequest("GET", "https://www.googleapis.com/drive/v3/files/"+fileID+"/export?mimeType=application/pdf&supportsAllDrives=true", nil)
					reqExp.Header.Set("Authorization", "Bearer "+token)
					respExp, errExp := client.Do(reqExp)
					if errExp == nil && respExp.StatusCode == 200 {
						defer respExp.Body.Close()
						targetPdf := destPath
						if !strings.HasSuffix(strings.ToLower(targetPdf), ".pdf") {
							targetPdf += ".pdf"
						}
						out, err := os.Create(targetPdf)
						if err != nil {
							return err
						}
						defer out.Close()
						_, err = io.Copy(out, respExp.Body)
						return err
					}
					if respExp != nil {
						respExp.Body.Close()
					}
				}

				if resp.StatusCode == 403 {
					if strings.Contains(bodyStr, "insufficientPermissions") || strings.Contains(bodyStr, "SCOPE_INSUFFICIENT") {
						return ErrScopeDriveRequired
					}
					if strings.Contains(bodyStr, "has not been used in project") || strings.Contains(bodyStr, "is disabled") {
						return fmt.Errorf("Google Drive API não ativada no projeto Google Cloud. Ative em: https://console.cloud.google.com/apis/library/drive.googleapis.com")
					}
					return fmt.Errorf("acesso não autorizado pelo Google Drive (HTTP 403)")
				}
				if resp.StatusCode == 401 {
					return ErrScopeDriveRequired
				}
			}
		}
	}

	// 2. Se falhar ou sem token, tenta download direto se o arquivo for público
	directURL := "https://drive.google.com/uc?export=download&id=" + fileID
	req, err := http.NewRequest("GET", directURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
		resp, err := client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			contentType := strings.ToLower(resp.Header.Get("Content-Type"))
			if resp.StatusCode == 200 && !strings.Contains(contentType, "text/html") {
				out, err := os.Create(destPath)
				if err != nil {
					return err
				}
				defer out.Close()
				_, err = io.Copy(out, resp.Body)
				return err
			}
		}
	}

	if token == "" {
		return ErrScopeDriveRequired
	}
	return ErrScopeDriveRequired
}

func DownloadTaskMaterials(t api.Task, targetDir, googleToken string) []DownloadResult {
	if len(t.Materials) == 0 {
		return nil
	}

	anexosDir := filepath.Join(targetDir, "anexos")
	_ = os.MkdirAll(anexosDir, 0755)

	client := &http.Client{Timeout: 30 * time.Second}
	var results []DownloadResult

	for _, m := range t.Materials {
		filename := sanitizeFileName(m.Title)
		if filename == "" {
			filename = "anexo"
		}
		destPath := filepath.Join(anexosDir, filename)

		// Se já foi baixado com sucesso no disco, reaproveita sem refazer requisição de rede
		if fi, err := os.Stat(destPath); err == nil && fi.Size() > 0 {
			results = append(results, DownloadResult{
				Title:    m.Title,
				FileName: filename,
				Path:     destPath,
				Success:  true,
			})
			continue
		}

		driveID := ExtractDriveID(m.URL)
		var err error

		if driveID != "" && googleToken != "" {
			err = downloadDriveFile(client, driveID, googleToken, destPath)
		} else if strings.HasPrefix(m.URL, "http://") || strings.HasPrefix(m.URL, "https://") {
			if !strings.Contains(m.URL, "drive.google.com") {
				err = downloadDirectURL(client, m.URL, destPath)
			} else {
				err = ErrScopeDriveRequired
			}
		} else if driveID != "" {
			err = ErrScopeDriveRequired
		}

		if err == nil {
			results = append(results, DownloadResult{
				Title:    m.Title,
				FileName: filename,
				Path:     destPath,
				Success:  true,
			})
		} else {
			results = append(results, DownloadResult{
				Title:    m.Title,
				FileName: filename,
				Path:     destPath,
				Success:  false,
				Error:    err,
			})
		}
	}
	return results
}
