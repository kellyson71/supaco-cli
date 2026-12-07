package ai

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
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
	Title         string
	FileName      string
	Path          string
	Success       bool
	ExtractedText string
	Error         error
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

// ExtractDocxText extrai o texto de arquivos .docx lendo o document.xml interno
func ExtractDocxText(path string) (string, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer r.Close()

	for _, f := range r.File {
		if f.Name == "word/document.xml" {
			rc, err := f.Open()
			if err != nil {
				return "", err
			}
			defer rc.Close()

			var sb strings.Builder
			decoder := xml.NewDecoder(rc)
			inText := false
			for {
				token, err := decoder.Token()
				if err != nil {
					break
				}
				switch se := token.(type) {
				case xml.StartElement:
					if se.Name.Local == "t" {
						inText = true
					}
				case xml.EndElement:
					if se.Name.Local == "t" {
						inText = false
					} else if se.Name.Local == "p" {
						sb.WriteString("\n")
					}
				case xml.CharData:
					if inText {
						sb.Write(se)
					}
				}
			}
			return strings.TrimSpace(sb.String()), nil
		}
	}
	return "", fmt.Errorf("document.xml não encontrado no arquivo docx")
}

// ExtractFileText tenta extrair texto legível de um arquivo (.docx, .pdf, .txt, .sql, etc.)
func ExtractFileText(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".docx":
		if t, err := ExtractDocxText(path); err == nil && len(t) > 0 {
			return t
		}
	case ".pdf":
		if p, err := exec.LookPath("pdftotext"); err == nil {
			cmd := exec.Command(p, path, "-")
			if out, err := cmd.Output(); err == nil && len(out) > 0 {
				return strings.TrimSpace(string(out))
			}
		}
	case ".txt", ".sql", ".md", ".json", ".csv", ".py", ".js", ".ts", ".html", ".xml", ".c", ".cpp", ".java":
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			if len(b) > 40000 {
				b = b[:40000]
			}
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

func DownloadTaskMaterials(t api.Task, targetDir, googleToken string) []DownloadResult {
	if len(t.Materials) == 0 {
		return nil
	}

	anexosDir := filepath.Join(targetDir, HiddenDir, "anexos") // fora do que vai para o GitHub
	if info, err := os.Stat(filepath.Join(targetDir, DeliverDir)); err == nil && info.IsDir() {
		anexosDir = filepath.Join(targetDir, "anexos") // modelo antigo
	}
	_ = os.MkdirAll(anexosDir, 0755)

	client := api.NewGoogleClient(30 * time.Second)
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
				Title:         m.Title,
				FileName:      filename,
				Path:          destPath,
				Success:       true,
				ExtractedText: ExtractFileText(destPath),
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
				Title:         m.Title,
				FileName:      filename,
				Path:          destPath,
				Success:       true,
				ExtractedText: ExtractFileText(destPath),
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
