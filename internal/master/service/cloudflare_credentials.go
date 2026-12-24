package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/hurried9326/mcui/internal/master/model"
)

type CloudflareCredentialView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Only the protected ACME file contains tokens. Never return its rows to handlers.
type cloudflareCredential struct {
	CloudflareCredentialView
	Token string `json:"token"`
}

func (s *ACMEService) credentialsPath() string {
	return filepath.Join(s.dataDir, "cloudflare-credentials.json")
}

func (s *ACMEService) readCredentials() ([]cloudflareCredential, error) {
	raw, err := os.ReadFile(s.credentialsPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	var rows []cloudflareCredential
	if err != nil || json.Unmarshal(raw, &rows) != nil {
		return nil, errors.New("cannot read Cloudflare credentials")
	}
	return rows, nil
}

func (s *ACMEService) writeCredentials(rows []cloudflareCredential) error {
	raw, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return writeProtectedFile(s.credentialsPath(), raw)
}

func (s *ACMEService) CloudflareCredentials() ([]CloudflareCredentialView, error) {
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	rows, err := s.readCredentials()
	if err != nil {
		return nil, err
	}
	out := make([]CloudflareCredentialView, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.CloudflareCredentialView)
	}
	return out, nil
}

func (s *ACMEService) SaveCloudflareCredential(id, name, token string) (CloudflareCredentialView, error) {
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	name, token = strings.TrimSpace(name), strings.TrimSpace(token)
	var empty CloudflareCredentialView
	if name == "" || len([]rune(name)) > 64 || strings.IndexFunc(name, unicode.IsControl) >= 0 || name == token {
		return empty, errors.New("provide a descriptive credential name (1–64 characters)")
	}
	if token == "" || len(token) > 4096 || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return empty, errors.New("invalid Cloudflare API token")
	}
	rows, err := s.readCredentials()
	if err != nil {
		return empty, err
	}
	index := -1
	for i, row := range rows {
		if row.ID == id {
			index = i
		} else if strings.EqualFold(row.Name, name) {
			return empty, errors.New("Cloudflare credential name already exists")
		}
	}
	if id == "" {
		id, err = newCertificateID()
		if err != nil {
			return empty, err
		}
		index = len(rows)
		rows = append(rows, cloudflareCredential{})
	} else if index < 0 {
		return empty, errors.New("Cloudflare credential not found")
	}
	view := CloudflareCredentialView{ID: id, Name: name}
	rows[index] = cloudflareCredential{CloudflareCredentialView: view, Token: token}
	return view, s.writeCredentials(rows)
}

func (s *ACMEService) DeleteCloudflareCredential(id string) error {
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	rows, err := s.readCredentials()
	if err != nil {
		return err
	}
	for i, row := range rows {
		if row.ID != id {
			continue
		}
		var count int64
		if err := s.db.Model(&model.ManagedCertificate{}).Where("cloudflare_credential_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errors.New("credential in use by managed certificates; rotate the token instead")
		}
		return s.writeCredentials(append(rows[:i], rows[i+1:]...))
	}
	return errors.New("Cloudflare credential not found")
}

func (s *ACMEService) credentialToken(id string) (string, error) {
	rows, err := s.readCredentials()
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if row.ID == id && row.Token != "" {
			return row.Token, nil
		}
	}
	return "", errors.New("Cloudflare credential not found")
}

func (s *ACMEService) certificateToken(row *model.ManagedCertificate) (string, error) {
	if row.CloudflareCredentialID != "" {
		return s.credentialToken(row.CloudflareCredentialID)
	}
	raw, err := os.ReadFile(filepath.Join(s.certDir(row.ID), "cloudflare-token"))
	if err != nil {
		return "", errors.New("cannot read certificate Cloudflare token")
	}
	return strings.TrimSpace(string(raw)), nil
}

// Serialize reference creation with deletion, without locking during external API calls.
func (s *ACMEService) insertCertificate(row *model.ManagedCertificate) error {
	s.credentialMu.Lock()
	defer s.credentialMu.Unlock()
	if row.CloudflareCredentialID != "" {
		if _, err := s.credentialToken(row.CloudflareCredentialID); err != nil {
			return err
		}
	}
	return s.db.Create(row).Error
}
