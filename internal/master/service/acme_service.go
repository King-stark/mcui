package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"gorm.io/gorm"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/proto"
)

const (
	acmeProductionURL = acme.LetsEncryptURL
	acmeStagingURL    = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

var certificateIDRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type ManagedCertificatePaths struct {
	CertificateFile string `json:"certificateFile"`
	PrivateKeyFile  string `json:"privateKeyFile"`
}

type ManagedCertificateView struct {
	CloudflareCredentialID string                             `json:"cloudflareCredentialId,omitempty"`
	ID                     string                             `json:"id"`
	Domains                []string                           `json:"domains"`
	Challenge              string                             `json:"challenge"`
	Directory              string                             `json:"directory"`
	Email                  string                             `json:"email,omitempty"`
	NodeIDs                []uint                             `json:"nodeIds"`
	NodePaths              map[string]ManagedCertificatePaths `json:"nodePaths"`
	Status                 string                             `json:"status"`
	LastError              string                             `json:"lastError,omitempty"`
	NotAfter               int64                              `json:"notAfter"`
	CreatedAt              int64                              `json:"createdAt"`
	UpdatedAt              int64                              `json:"updatedAt"`
}

type CreateManagedCertificateRequest struct {
	CloudflareCredentialID string   `json:"cloudflareCredentialId,omitempty"`
	DNSNodeID              uint     `json:"dnsNodeId,omitempty"`
	DNSAddresses           []string `json:"dnsAddresses,omitempty"`
	Domains                []string `json:"domains"`
	Challenge              string   `json:"challenge"`
	CloudflareToken        string   `json:"cloudflareToken,omitempty"`
	Directory              string   `json:"directory"`
	Email                  string   `json:"email,omitempty"`
	NodeIDs                []uint   `json:"nodeIds"`
}

type ACMEService struct {
	credentialMu sync.Mutex
	dnsMu        sync.Mutex
	db           *gorm.DB
	tunnels      *tunnel.Manager
	dataDir      string
	issueMu      sync.Mutex
	deployMu     sync.Mutex
	challengeMu  sync.RWMutex
	challenges   map[string]string
	eventHook    func(eventType, title, body string)
}

func (s *ACMEService) SetEventHook(fn func(eventType, title, body string)) {
	s.eventHook = fn
}

func NewACMEService(db *gorm.DB, tunnels *tunnel.Manager, dataDir string) (*ACMEService, error) {
	if strings.TrimSpace(dataDir) == "" {
		dataDir = filepath.Join("bin", "acme")
	} else {
		dataDir = filepath.Join(dataDir, "acme")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create ACME storage: %w", err)
	}
	return &ACMEService{db: db, tunnels: tunnels, dataDir: dataDir, challenges: make(map[string]string)}, nil
}

func (s *ACMEService) List() ([]ManagedCertificateView, error) {
	var rows []model.ManagedCertificate
	if err := s.db.Order("created_at desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]ManagedCertificateView, 0, len(rows))
	for _, row := range rows {
		out = append(out, certificateView(row))
	}
	return out, nil
}

func certificateView(row model.ManagedCertificate) ManagedCertificateView {
	var domains []string
	var nodeIDs []uint
	var paths map[string]ManagedCertificatePaths
	_ = json.Unmarshal([]byte(row.Domains), &domains)
	_ = json.Unmarshal([]byte(row.NodeIDs), &nodeIDs)
	_ = json.Unmarshal([]byte(row.NodePaths), &paths)
	if paths == nil {
		paths = map[string]ManagedCertificatePaths{}
	}
	return ManagedCertificateView{
		CloudflareCredentialID: row.CloudflareCredentialID, ID: row.ID, Domains: domains, Challenge: row.Challenge, Directory: row.DirectoryURL,
		Email: row.Email, NodeIDs: nodeIDs, NodePaths: paths, Status: row.Status,
		LastError: row.LastError, NotAfter: row.NotAfter, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func (s *ACMEService) Create(ctx context.Context, req CreateManagedCertificateRequest) (ManagedCertificateView, error) {
	challenge := strings.ToLower(strings.TrimSpace(req.Challenge))
	if challenge != "dns-01" && challenge != "http-01" {
		return ManagedCertificateView{}, errors.New("challenge must be dns-01 or http-01")
	}
	domains, _, err := normalizeCertificateIdentifiers(req.Domains, challenge)
	if err != nil {
		return ManagedCertificateView{}, err
	}
	if challenge == "http-01" {
		for _, name := range domains {
			if strings.HasPrefix(name, "*.") {
				return ManagedCertificateView{}, errors.New("HTTP-01 cannot issue wildcard certificates")
			}
		}
	}
	quickDNS := req.DNSNodeID != 0 || len(req.DNSAddresses) != 0
	if challenge == "dns-01" {
		if (strings.TrimSpace(req.CloudflareToken) == "") == (req.CloudflareCredentialID == "") {
			return ManagedCertificateView{}, errors.New("provide either a saved Cloudflare credential or an API token for DNS-01")
		}
	} else if quickDNS || req.CloudflareCredentialID != "" {
		return ManagedCertificateView{}, errors.New("Cloudflare credentials and quick DNS require DNS-01")
	}
	directory := strings.TrimSpace(req.Directory)
	if directory == "" || directory == "production" {
		directory = acmeProductionURL
	} else if directory == "staging" {
		directory = acmeStagingURL
	} else if directory != acmeProductionURL && directory != acmeStagingURL {
		return ManagedCertificateView{}, errors.New("ACME directory must be Let's Encrypt production or staging")
	}
	if strings.TrimSpace(req.Email) != "" && !strings.Contains(req.Email, "@") {
		return ManagedCertificateView{}, errors.New("email address is invalid")
	}
	if err := s.validateNodeIDs(req.NodeIDs); err != nil {
		return ManagedCertificateView{}, err
	}
	id, err := newCertificateID()
	if err != nil {
		return ManagedCertificateView{}, err
	}
	domainJSON, _ := json.Marshal(domains)
	nodeJSON, _ := json.Marshal(uniqueNodeIDs(req.NodeIDs))
	row := model.ManagedCertificate{
		CloudflareCredentialID: req.CloudflareCredentialID, ID: id, Domains: string(domainJSON), Challenge: challenge, DirectoryURL: directory,
		Email: strings.TrimSpace(req.Email), NodeIDs: string(nodeJSON), Status: "issuing",
	}
	dir := s.certDir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ManagedCertificateView{}, err
	}
	if challenge == "dns-01" && req.CloudflareCredentialID == "" {
		if err := writeProtectedFile(filepath.Join(dir, "cloudflare-token"), []byte(strings.TrimSpace(req.CloudflareToken))); err != nil {
			_ = os.RemoveAll(dir)
			return ManagedCertificateView{}, err
		}
	}
	if quickDNS {
		if err := s.publishNodeDNS(ctx, domains, req); err != nil {
			_ = os.RemoveAll(dir)
			return ManagedCertificateView{}, err
		}
	}
	if err := s.insertCertificate(&row); err != nil {
		_ = os.RemoveAll(dir)
		return ManagedCertificateView{}, err
	}
	if err := s.obtainAndStore(ctx, &row); err != nil {
		row.Status = "error"
		row.LastError = err.Error()
		_ = s.db.Save(&row).Error
		return certificateView(row), err
	}
	if err := s.deployToConfiguredNodes(ctx, &row); err != nil {
		row.LastError = err.Error()
		_ = s.db.Save(&row).Error
	}
	return certificateView(row), nil
}

func (s *ACMEService) Renew(ctx context.Context, id string) (ManagedCertificateView, error) {
	if !certificateIDRE.MatchString(id) {
		return ManagedCertificateView{}, errors.New("invalid certificate id")
	}
	var row model.ManagedCertificate
	if err := s.db.First(&row, "id = ?", id).Error; err != nil {
		return ManagedCertificateView{}, err
	}
	if err := s.obtainAndStore(ctx, &row); err != nil {
		row.Status = "error"
		row.LastError = err.Error()
		_ = s.db.Save(&row).Error
		return certificateView(row), err
	}
	if err := s.deployToConfiguredNodes(ctx, &row); err != nil {
		row.LastError = err.Error()
		_ = s.db.Save(&row).Error
	}
	return certificateView(row), nil
}

func (s *ACMEService) Deploy(ctx context.Context, id string, nodeIDs []uint) (ManagedCertificateView, error) {
	if !certificateIDRE.MatchString(id) {
		return ManagedCertificateView{}, errors.New("invalid certificate id")
	}
	var row model.ManagedCertificate
	if err := s.db.First(&row, "id = ?", id).Error; err != nil {
		return ManagedCertificateView{}, err
	}
	if row.NotAfter == 0 {
		return ManagedCertificateView{}, errors.New("certificate has not been issued yet")
	}
	if len(nodeIDs) == 0 {
		var stored []uint
		_ = json.Unmarshal([]byte(row.NodeIDs), &stored)
		nodeIDs = stored
	}
	if err := s.validateNodeIDs(nodeIDs); err != nil {
		return ManagedCertificateView{}, err
	}
	var stored []uint
	_ = json.Unmarshal([]byte(row.NodeIDs), &stored)
	mergedNodeIDs, _ := json.Marshal(uniqueNodeIDs(append(stored, nodeIDs...)))
	row.NodeIDs = string(mergedNodeIDs)
	if err := s.deploy(ctx, &row, nodeIDs); err != nil {
		row.LastError = err.Error()
		_ = s.db.Save(&row).Error
		return certificateView(row), err
	}
	row.LastError = ""
	_ = s.db.Save(&row).Error
	return certificateView(row), nil
}

func (s *ACMEService) Delete(id string) error {
	if !certificateIDRE.MatchString(id) {
		return errors.New("invalid certificate id")
	}
	var row model.ManagedCertificate
	err := s.db.First(&row, "id = ?", id).Error
	if err != nil {
		return err
	}
	if err := s.db.Delete(&model.ManagedCertificate{}, "id = ?", id).Error; err != nil {
		return err
	}
	if s.tunnels != nil {
		var nodeIDs []uint
		_ = json.Unmarshal([]byte(row.NodeIDs), &nodeIDs)
		var paths map[string]ManagedCertificatePaths
		_ = json.Unmarshal([]byte(row.NodePaths), &paths)
		for k := range paths {
			if nid, perr := strconv.ParseUint(k, 10, 64); perr == nil && nid > 0 {
				nodeIDs = append(nodeIDs, uint(nid))
			}
		}
		for _, nid := range uniqueNodeIDs(nodeIDs) {
			if s.tunnels.IsOnline(nid) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = s.tunnels.DeleteCertificate(ctx, nid, id)
				cancel()
			}
		}
	}
	return os.RemoveAll(s.certDir(id))
}

func (s *ACMEService) ChallengeResponse(token string) (string, bool) {
	s.challengeMu.RLock()
	defer s.challengeMu.RUnlock()
	value, ok := s.challenges[token]
	return value, ok
}

func (s *ACMEService) obtainAndStore(ctx context.Context, row *model.ManagedCertificate) error {
	s.issueMu.Lock()
	defer s.issueMu.Unlock()
	client, err := s.acmeClient(ctx, row)
	if err != nil {
		return err
	}
	var domains []string
	if err := json.Unmarshal([]byte(row.Domains), &domains); err != nil {
		return err
	}
	authzIDs := make([]acme.AuthzID, 0, len(domains))
	var dnsNames []string
	var ipAddrs []net.IP
	for _, d := range domains {
		if ip := net.ParseIP(d); ip != nil {
			authzIDs = append(authzIDs, acme.AuthzID{Type: "ip", Value: ip.String()})
			ipAddrs = append(ipAddrs, ip)
		} else {
			authzIDs = append(authzIDs, acme.AuthzID{Type: "dns", Value: d})
			dnsNames = append(dnsNames, d)
		}
	}
	orderOpts := buildACMEOrderOptions(ipAddrs)
	order, err := client.AuthorizeOrder(ctx, authzIDs, orderOpts...)
	if err != nil {
		return fmt.Errorf("create ACME order: %w", err)
	}
	var targetNodeIDs []uint
	_ = json.Unmarshal([]byte(row.NodeIDs), &targetNodeIDs)
	targetNodeIDs = uniqueNodeIDs(targetNodeIDs)
	var cloudflare *cloudflareDNS
	if row.Challenge == "dns-01" {
		token, err := s.certificateToken(row)
		if err != nil {
			return fmt.Errorf("read Cloudflare token: %w", err)
		}
		cloudflare = newCloudflareDNS(token)
	}
	for _, authzURL := range order.AuthzURLs {
		authz, err := client.GetAuthorization(ctx, authzURL)
		if err != nil {
			return fmt.Errorf("read ACME authorization: %w", err)
		}
		if authz.Status == acme.StatusValid {
			continue
		}
		fulfilled := false
		for _, challenge := range authz.Challenges {
			if challenge.Type != row.Challenge {
				continue
			}
			cleanup, err := s.fulfillChallenge(ctx, client, cloudflare, challenge, authz.Identifier.Value, targetNodeIDs)
			if err != nil {
				return err
			}
			_, acceptErr := client.Accept(ctx, challenge)
			if acceptErr == nil {
				_, acceptErr = client.WaitAuthorization(ctx, authz.URI)
			}
			cleanup()
			if acceptErr != nil {
				return fmt.Errorf("validate ACME authorization for %s: %w", authz.Identifier.Value, acceptErr)
			}
			fulfilled = true
			break
		}
		if !fulfilled {
			return fmt.Errorf("ACME server did not offer %s for %s", row.Challenge, authz.Identifier.Value)
		}
	}
	readyOrder, err := client.WaitOrder(ctx, order.URI)
	if err != nil {
		return fmt.Errorf("wait for ACME order: %w", err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	csrTpl := &x509.CertificateRequest{
		DNSNames:    dnsNames,
		IPAddresses: ipAddrs,
	}
	if len(dnsNames) > 0 {
		csrTpl.Subject = pkix.Name{CommonName: strings.TrimPrefix(dnsNames[0], "*.")}
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, csrTpl, key)
	if err != nil {
		return err
	}
	der, _, err := client.CreateCertFromOrder(ctx, readyOrder, csr, true)
	if err != nil {
		return fmt.Errorf("download issued certificate: %w", err)
	}
	var certPEM []byte
	for _, block := range der {
		certPEM = append(certPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: block})...)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	parsed, err := x509.ParseCertificate(der[0])
	if err != nil {
		return err
	}
	if err := writeProtectedFile(filepath.Join(s.certDir(row.ID), "fullchain.pem"), certPEM); err != nil {
		return err
	}
	if err := writeProtectedFile(filepath.Join(s.certDir(row.ID), "privkey.pem"), keyPEM); err != nil {
		return err
	}
	row.NotAfter = parsed.NotAfter.UnixMilli()
	row.Status = "active"
	row.LastError = ""
	return s.db.Save(row).Error
}

func (s *ACMEService) acmeClient(ctx context.Context, row *model.ManagedCertificate) (*acme.Client, error) {
	keyPath := filepath.Join(s.certDir(row.ID), "account-key.pem")
	var key *ecdsa.PrivateKey
	if raw, err := os.ReadFile(keyPath); err == nil {
		block, _ := pem.Decode(raw)
		if block == nil {
			return nil, errors.New("stored ACME account key is invalid")
		}
		if parsed, e := x509.ParsePKCS8PrivateKey(block.Bytes); e == nil {
			key, _ = parsed.(*ecdsa.PrivateKey)
		} else if parsed, e := x509.ParseECPrivateKey(block.Bytes); e == nil {
			key = parsed
		} else {
			return nil, errors.New("stored ACME account key is invalid")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if key == nil {
		var err error
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return nil, err
		}
		if err := writeProtectedFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
			return nil, err
		}
	}
	client := &acme.Client{Key: key, DirectoryURL: row.DirectoryURL, UserAgent: "mcui-master"}
	accountPath := filepath.Join(s.certDir(row.ID), "account.json")
	if raw, err := os.ReadFile(accountPath); err == nil {
		var account struct {
			URI string `json:"uri"`
		}
		if json.Unmarshal(raw, &account) == nil && account.URI != "" {
			client.KID = acme.KeyID(account.URI)
			return client, nil
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	account := &acme.Account{}
	if row.Email != "" {
		account.Contact = []string{"mailto:" + row.Email}
	}
	registered, err := client.Register(ctx, account, acme.AcceptTOS)
	if err != nil {
		return nil, fmt.Errorf("register ACME account: %w", err)
	}
	client.KID = acme.KeyID(registered.URI)
	accountJSON, _ := json.Marshal(struct {
		URI string `json:"uri"`
	}{registered.URI})
	if err := writeProtectedFile(accountPath, accountJSON); err != nil {
		return nil, err
	}
	return client, nil
}

func (s *ACMEService) fulfillChallenge(ctx context.Context, client *acme.Client, dns *cloudflareDNS, challenge *acme.Challenge, domain string, targetNodeIDs []uint) (func(), error) {
	switch challenge.Type {
	case "http-01":
		response, err := client.HTTP01ChallengeResponse(challenge.Token)
		if err != nil {
			return func() {}, err
		}
		s.challengeMu.Lock()
		s.challenges[challenge.Token] = response
		s.challengeMu.Unlock()

		var pushedNodes []uint
		if s.tunnels != nil {
			req := proto.ACMEHTTP01ChallengeRequest{Token: challenge.Token, KeyAuth: response}
			for _, nodeID := range targetNodeIDs {
				if !s.tunnels.IsOnline(nodeID) {
					continue
				}
				pushCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				res, pushErr := s.tunnels.SetACMEHTTP01(pushCtx, nodeID, req)
				cancel()
				if pushErr != nil {
					slog.Warn("failed to push ACME HTTP-01 challenge to node", "nodeId", nodeID, "err", pushErr)
					continue
				}
				if !res.Listening {
					slog.Info("node could not bind port 80 for ACME HTTP-01 (falling back to Master proxy)", "nodeId", nodeID, "reason", res.Message)
					continue
				}
				pushedNodes = append(pushedNodes, nodeID)
			}
		}

		return func() {
			s.challengeMu.Lock()
			delete(s.challenges, challenge.Token)
			s.challengeMu.Unlock()
			if s.tunnels != nil && len(pushedNodes) > 0 {
				for _, nodeID := range pushedNodes {
					cleanCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					_ = s.tunnels.DeleteACMEHTTP01(cleanCtx, nodeID, challenge.Token)
					cancel()
				}
			}
		}, nil
	case "dns-01":
		if dns == nil {
			return func() {}, errors.New("DNS-01 requires Cloudflare token")
		}
		value, err := client.DNS01ChallengeRecord(challenge.Token)
		if err != nil {
			return func() {}, err
		}
		recordID, recordName, err := dns.createTXT(ctx, domain, value)
		if err != nil {
			return func() {}, err
		}
		cleanup := func() { _ = dns.deleteTXT(context.Background(), domain, recordID) }
		if err := dns.waitTXT(ctx, recordName, value); err != nil {
			cleanup()
			return func() {}, err
		}
		return cleanup, nil
	default:
		return func() {}, fmt.Errorf("unsupported ACME challenge %q", challenge.Type)
	}
}

func (s *ACMEService) deployToConfiguredNodes(ctx context.Context, row *model.ManagedCertificate) error {
	var nodeIDs []uint
	_ = json.Unmarshal([]byte(row.NodeIDs), &nodeIDs)
	if len(nodeIDs) == 0 {
		return nil
	}
	return s.deploy(ctx, row, nodeIDs)
}

func (s *ACMEService) deploy(ctx context.Context, row *model.ManagedCertificate, nodeIDs []uint) error {
	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	if s.tunnels == nil {
		return errors.New("node tunnel manager is unavailable")
	}
	certPEM, err := os.ReadFile(filepath.Join(s.certDir(row.ID), "fullchain.pem"))
	if err != nil {
		return err
	}
	keyPEM, err := os.ReadFile(filepath.Join(s.certDir(row.ID), "privkey.pem"))
	if err != nil {
		return err
	}
	var paths map[string]ManagedCertificatePaths
	_ = json.Unmarshal([]byte(row.NodePaths), &paths)
	if paths == nil {
		paths = make(map[string]ManagedCertificatePaths)
	}
	var failures []string
	for _, nodeID := range uniqueNodeIDs(nodeIDs) {
		pushCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		result, pushErr := s.tunnels.DeployCertificate(pushCtx, nodeID, proto.DeployCertificateRequest{
			ID: row.ID, CertificatePEM: string(certPEM), PrivateKeyPEM: string(keyPEM),
		})
		cancel()
		if pushErr != nil {
			failures = append(failures, fmt.Sprintf("node %d: %v", nodeID, pushErr))
			continue
		}
		paths[fmt.Sprint(nodeID)] = ManagedCertificatePaths{CertificateFile: result.CertificateFile, PrivateKeyFile: result.PrivateKeyFile}
		for _, warning := range result.Warnings {
			failures = append(failures, fmt.Sprintf("node %d: %s", nodeID, warning))
		}
	}
	pathsJSON, _ := json.Marshal(paths)
	row.NodePaths = string(pathsJSON)
	if err := s.db.Save(row).Error; err != nil {
		return err
	}
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "; "))
	}
	return nil
}

func (s *ACMEService) validateNodeIDs(ids []uint) error {
	for _, id := range uniqueNodeIDs(ids) {
		var count int64
		if err := s.db.Model(&model.Node{}).Where("id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("node %d does not exist", id)
		}
	}
	return nil
}

func (s *ACMEService) RenewDue(ctx context.Context) {
	var rows []model.ManagedCertificate
	if err := s.db.Where("not_after > 0").Find(&rows).Error; err != nil {
		return
	}
	for i := range rows {
		var ids []string
		_ = json.Unmarshal([]byte(rows[i].Domains), &ids)
		isIPCert := identifiersContainIP(ids)
		renewWindow := 30 * 24 * time.Hour
		alertWindow := 7 * 24 * time.Hour
		if isIPCert {
			// Short-lived IP certificates (~6 days) renew within 48h of expiry.
			renewWindow = 48 * time.Hour
			alertWindow = 24 * time.Hour
		}
		if rows[i].NotAfter > time.Now().Add(renewWindow).UnixMilli() {
			continue
		}
		renewCtx, cancel := context.WithTimeout(ctx, 12*time.Minute)
		renewed, err := s.Renew(renewCtx, rows[i].ID)
		cancel()
		domainLabel := rows[i].Domains
		if len(renewed.Domains) > 0 {
			domainLabel = strings.Join(renewed.Domains, ", ")
		}
		if err != nil {
			slog.Error("ACME certificate renewal failed", "certificateId", rows[i].ID, "err", err)
			if s.eventHook != nil {
				s.eventHook("cert_expiry",
					fmt.Sprintf("ACME 证书续期失败 (%s)", domainLabel),
					fmt.Sprintf("证书 %s 自动续期失败: %v", rows[i].ID, err),
				)
			}
		} else if renewed.NotAfter > 0 && renewed.NotAfter <= time.Now().Add(alertWindow).UnixMilli() && s.eventHook != nil {
			s.eventHook("cert_expiry",
				fmt.Sprintf("ACME 证书临期提醒 (%s)", domainLabel),
				fmt.Sprintf("证书 %s 即将过期，请检查自动续期与节点下发状态。", rows[i].ID),
			)
		}
	}
}

func buildACMEOrderOptions(ipAddrs []net.IP) []acme.OrderOption {
	if len(ipAddrs) == 0 {
		return nil
	}
	return []acme.OrderOption{acme.WithOrderIssuanceProfile("shortlived")}
}

func identifiersContainIP(items []string) bool {
	for _, s := range items {
		if net.ParseIP(strings.Trim(strings.TrimSpace(s), "[]")) != nil {
			return true
		}
	}
	return false
}

func isPublicACMEIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	return true
}

func normalizeCertificateIdentifiers(raw []string, challenge string) ([]string, bool, error) {
	if challenge != "http-01" {
		domains, err := normalizeCertificateDomains(raw)
		return domains, false, err
	}
	seen := map[string]bool{}
	var out []string
	hasIP := false
	for _, input := range raw {
		trimmed := strings.TrimSpace(input)
		if trimmed == "" {
			return nil, false, fmt.Errorf("invalid certificate identifier %q", input)
		}
		bareIP := strings.Trim(trimmed, "[]")
		if ip := net.ParseIP(bareIP); ip != nil {
			if !isPublicACMEIP(ip) {
				return nil, false, fmt.Errorf("IP certificate requires a public unicast IP address: %q", input)
			}
			canon := ip.String()
			hasIP = true
			if !seen[canon] {
				seen[canon] = true
				out = append(out, canon)
			}
			continue
		}
		single, err := normalizeCertificateDomains([]string{trimmed})
		if err != nil {
			return nil, false, err
		}
		for _, d := range single {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	if len(out) == 0 || len(out) > 100 {
		return nil, false, errors.New("provide between 1 and 100 certificate domains or public IPs")
	}
	return out, hasIP, nil
}

func normalizeCertificateDomains(raw []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, input := range raw {
		domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(input), "."))
		if domain == "" || net.ParseIP(strings.TrimPrefix(domain, "*.")) != nil {
			return nil, fmt.Errorf("invalid certificate domain %q", input)
		}
		wildcard := strings.HasPrefix(domain, "*.")
		host := strings.TrimPrefix(domain, "*.")
		if len(host) > 253 || strings.ContainsAny(host, " /:@") {
			return nil, fmt.Errorf("invalid certificate domain %q", input)
		}
		for _, label := range strings.Split(host, ".") {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return nil, fmt.Errorf("invalid certificate domain %q", input)
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
					return nil, fmt.Errorf("domain must use ASCII DNS labels: %q", input)
				}
			}
		}
		if !strings.Contains(host, ".") {
			return nil, fmt.Errorf("certificate domain %q must be a fully qualified domain", input)
		}
		if wildcard && !strings.Contains(host, ".") {
			return nil, fmt.Errorf("wildcard certificate domain %q is invalid", input)
		}
		if !seen[domain] {
			seen[domain] = true
			out = append(out, domain)
		}
	}
	if len(out) == 0 || len(out) > 100 {
		return nil, errors.New("provide between 1 and 100 certificate domains")
	}
	return out, nil
}

func uniqueNodeIDs(ids []uint) []uint {
	seen := map[uint]bool{}
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id != 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func newCertificateID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func (s *ACMEService) certDir(id string) string { return filepath.Join(s.dataDir, id) }

func writeProtectedFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".secret-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

type cloudflareDNS struct {
	token  string
	client *http.Client
}

func (d *cloudflareDNS) createTXT(ctx context.Context, domain, value string) (string, string, error) {
	zoneID, err := d.findZone(ctx, strings.TrimPrefix(domain, "*."))
	if err != nil {
		return "", "", err
	}
	name := "_acme-challenge." + strings.TrimPrefix(domain, "*.")
	body, _ := json.Marshal(map[string]any{"type": "TXT", "name": name, "content": value, "ttl": 120})
	var response struct {
		Success bool `json:"success"`
		Result  struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	if err := d.request(ctx, http.MethodPost, "zones/"+url.PathEscape(zoneID)+"/dns_records", body, &response); err != nil {
		return "", "", err
	}
	if !response.Success || response.Result.ID == "" {
		return "", "", errors.New("Cloudflare could not create TXT record")
	}
	return response.Result.ID, name, nil
}

func (d *cloudflareDNS) deleteTXT(ctx context.Context, domain, id string) error {
	zoneID, err := d.findZone(ctx, strings.TrimPrefix(domain, "*."))
	if err != nil {
		return err
	}
	return d.request(ctx, http.MethodDelete, "zones/"+url.PathEscape(zoneID)+"/dns_records/"+url.PathEscape(id), nil, nil)
}

func (d *cloudflareDNS) findZone(ctx context.Context, domain string) (string, error) {
	labels := strings.Split(domain, ".")
	for i := 0; i < len(labels)-1; i++ {
		candidate := strings.Join(labels[i:], ".")
		query := url.Values{"name": []string{candidate}, "status": []string{"active"}}
		var response struct {
			Success bool `json:"success"`
			Result  []struct {
				ID string `json:"id"`
			} `json:"result"`
		}
		if err := d.request(ctx, http.MethodGet, "zones?"+query.Encode(), nil, &response); err != nil {
			return "", err
		}
		if response.Success && len(response.Result) > 0 {
			return response.Result[0].ID, nil
		}
	}
	return "", fmt.Errorf("no active Cloudflare zone found for %s", domain)
}

func (d *cloudflareDNS) waitTXT(ctx context.Context, name, value string) error {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	deadline := time.NewTimer(2 * time.Minute)
	defer deadline.Stop()
	for {
		values, err := net.LookupTXT(name)
		if err == nil {
			for _, v := range values {
				if v == value {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("DNS TXT record %s did not propagate within two minutes", name)
		case <-ticker.C:
		}
	}
}

func (d *cloudflareDNS) request(ctx context.Context, method, endpoint string, body []byte, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, "https://api.cloudflare.com/client/v4/"+endpoint, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+d.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Cloudflare API returned HTTP %d", resp.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return err
		}
	}
	return nil
}
