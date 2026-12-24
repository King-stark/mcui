package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/netutil"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	notifySettingsKey          = "notify_settings"
	DefaultNodeOfflineGraceSec = 60
	MaxNodeOfflineGraceSec     = 3600
)

type NotificationSettings struct {
	TelegramEnabled        bool   `json:"telegramEnabled"`
	TelegramBotToken       string `json:"telegramBotToken,omitempty"`
	TelegramChatIDs        string `json:"telegramChatIds,omitempty"`
	TelegramAllowedUserIDs string `json:"telegramAllowedUserIds,omitempty"`
	TelegramBotOps         bool   `json:"telegramBotOps"`

	WebhookEnabled bool   `json:"webhookEnabled"`
	WebhookURL     string `json:"webhookUrl,omitempty"`
	WebhookSecret  string `json:"webhookSecret,omitempty"`

	EmailEnabled bool   `json:"emailEnabled"`
	SMTPHost     string `json:"smtpHost,omitempty"`
	SMTPPort     int    `json:"smtpPort"`
	SMTPUsername string `json:"smtpUsername,omitempty"`
	SMTPPassword string `json:"smtpPassword,omitempty"`
	SMTPFrom     string `json:"smtpFrom,omitempty"`
	SMTPTo       string `json:"smtpTo,omitempty"`
	SMTPUseTLS   bool   `json:"smtpUseTls"`

	OnNodeOffline       bool `json:"onNodeOffline"`
	NodeOfflineGraceSec int  `json:"nodeOfflineGraceSec"`
	OnCoreCrash         bool `json:"onCoreCrash"`
	OnNodeQuota         bool `json:"onNodeQuota"`
	OnNodeRenewal       bool `json:"onNodeRenewal"`
	OnClientQuota       bool `json:"onClientQuota"`
	OnCertExpiry        bool `json:"onCertExpiry"`
	OnLoginAlert        bool `json:"onLoginAlert"`
	OnRealityWatch      bool `json:"onRealityWatch"`
}

type NotifyService struct {
	db         *gorm.DB
	httpClient *http.Client
}

func NewNotifyService(gdb *gorm.DB) *NotifyService {
	return &NotifyService{
		db:         gdb,
		httpClient: netutil.NewDynamicSafeHTTPClient(15*time.Second, netutil.IntegrationPolicy, false),
	}
}

func defaultNotificationSettings() NotificationSettings {
	return NotificationSettings{
		SMTPPort:            587,
		SMTPUseTLS:          true,
		OnNodeOffline:       true,
		NodeOfflineGraceSec: DefaultNodeOfflineGraceSec,
		OnCoreCrash:         true,
		OnClientQuota:       true,
		OnCertExpiry:        true,
		OnLoginAlert:        true,
		OnRealityWatch:      true,
	}
}

func (s *NotifyService) loadRawSettings() (NotificationSettings, error) {
	cfg := defaultNotificationSettings()
	var row model.Setting
	err := s.db.Where("key = ?", notifySettingsKey).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if strings.TrimSpace(row.Value) != "" {
		_ = json.Unmarshal([]byte(row.Value), &cfg)
	}
	if cfg.SMTPPort <= 0 {
		cfg.SMTPPort = 587
	}
	return cfg, nil
}

func (s *NotifyService) GetSettings() (NotificationSettings, error) {
	cfg, err := s.loadRawSettings()
	if err != nil {
		return cfg, err
	}
	cfg.TelegramBotToken = maskIfSet(cfg.TelegramBotToken)
	cfg.WebhookSecret = maskIfSet(cfg.WebhookSecret)
	cfg.SMTPPassword = maskIfSet(cfg.SMTPPassword)
	return cfg, nil
}

func (s *NotifyService) UpdateSettings(in NotificationSettings) (NotificationSettings, error) {
	existing, err := s.loadRawSettings()
	if err != nil {
		return NotificationSettings{}, err
	}
	if in.NodeOfflineGraceSec < 0 || in.NodeOfflineGraceSec > MaxNodeOfflineGraceSec {
		return NotificationSettings{}, fmt.Errorf("nodeOfflineGraceSec must be between 0 and %d", MaxNodeOfflineGraceSec)
	}
	if strings.TrimSpace(in.TelegramBotToken) != "" && strings.TrimSpace(in.TelegramBotToken) != secretMaskValue {
		if err := validateTelegramBotToken(in.TelegramBotToken); err != nil {
			return NotificationSettings{}, err
		}
	}
	if strings.TrimSpace(in.WebhookURL) != "" {
		if _, uerr := netutil.ValidateHTTPURL(in.WebhookURL, false); uerr != nil {
			return NotificationSettings{}, errors.New("webhookUrl must be a valid http or https URL")
		}
	}
	if isMaskedSecretReuse(in.WebhookSecret, existing.WebhookSecret) {
		if normalizedEndpointKey(in.WebhookURL) != normalizedEndpointKey(existing.WebhookURL) {
			return NotificationSettings{}, errors.New("webhookSecret must be re-entered when changing webhookUrl")
		}
	}
	nextSMTPPort := in.SMTPPort
	if nextSMTPPort <= 0 || nextSMTPPort > 65535 {
		nextSMTPPort = 587
	}
	if isMaskedSecretReuse(in.SMTPPassword, existing.SMTPPassword) {
		if !strings.EqualFold(strings.TrimSpace(in.SMTPHost), strings.TrimSpace(existing.SMTPHost)) ||
			nextSMTPPort != existing.SMTPPort ||
			strings.TrimSpace(in.SMTPUsername) != strings.TrimSpace(existing.SMTPUsername) ||
			(existing.SMTPUseTLS && !in.SMTPUseTLS) {
			return NotificationSettings{}, errors.New("smtpPassword must be re-entered when changing SMTP host, port, username, or disabling TLS")
		}
	}

	next := in
	next.TelegramBotToken = preserveSecret(in.TelegramBotToken, existing.TelegramBotToken)
	next.WebhookSecret = preserveSecret(in.WebhookSecret, existing.WebhookSecret)
	next.SMTPPassword = preserveSecret(in.SMTPPassword, existing.SMTPPassword)
	if next.SMTPPort <= 0 || next.SMTPPort > 65535 {
		next.SMTPPort = 587
	}

	raw, err := json.Marshal(next)
	if err != nil {
		return NotificationSettings{}, err
	}
	if err := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&model.Setting{Key: notifySettingsKey, Value: string(raw)}).Error; err != nil {
		return NotificationSettings{}, err
	}
	return s.GetSettings()
}

// GetNodeOfflineGraceDuration returns the configured cooldown duration before
// dispatching a node offline alert.
func (s *NotifyService) GetNodeOfflineGraceDuration() time.Duration {
	cfg, err := s.loadRawSettings()
	if err != nil {
		return time.Duration(DefaultNodeOfflineGraceSec) * time.Second
	}
	if cfg.NodeOfflineGraceSec <= 0 {
		return 0
	}
	if cfg.NodeOfflineGraceSec > MaxNodeOfflineGraceSec {
		return time.Duration(MaxNodeOfflineGraceSec) * time.Second
	}
	return time.Duration(cfg.NodeOfflineGraceSec) * time.Second
}

func (s *NotifyService) GetTelegramBotConfig() (bool, string, map[int64]bool, map[int64]bool) {
	cfg, err := s.loadRawSettings()
	if err != nil || !cfg.TelegramBotOps || strings.TrimSpace(cfg.TelegramBotToken) == "" {
		return false, "", nil, nil
	}
	allowedChats := make(map[int64]bool)
	for _, part := range strings.Split(cfg.TelegramChatIDs, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id != 0 {
			allowedChats[id] = true
		}
	}
	allowedUsers := make(map[int64]bool)
	for _, part := range strings.Split(cfg.TelegramAllowedUserIDs, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			allowedUsers[id] = true
		}
	}
	if len(allowedChats) == 0 && len(allowedUsers) == 0 {
		return false, "", nil, nil
	}
	return true, strings.TrimSpace(cfg.TelegramBotToken), allowedChats, allowedUsers
}

// Notify dispatches an alert asynchronously to all enabled notification channels.
func (s *NotifyService) Notify(eventType, title, body string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := s.dispatch(ctx, eventType, title, body, false); err != nil {
			slog.Warn("notification dispatch error", "event", eventType, "err", sanitizeTelegramError(err))
		}
	}()
}

// SendTest sends a synchronous test notification to all enabled channels and reports any errors.
func (s *NotifyService) SendTest(ctx context.Context) error {
	return s.dispatch(ctx, "test", "MCUI 测试告警", fmt.Sprintf("这是一条来自 MCUI 控制面板的测试通知 (%s)。", time.Now().Format(time.RFC3339)), true)
}

func (s *NotifyService) dispatch(ctx context.Context, eventType, title, body string, force bool) error {
	cfg, err := s.loadRawSettings()
	if err != nil {
		return err
	}
	if !force {
		switch eventType {
		case "node_offline":
			if !cfg.OnNodeOffline {
				return nil
			}
		case "core_crash":
			if !cfg.OnCoreCrash {
				return nil
			}
		case "node_renewal":
			if !cfg.OnNodeRenewal {
				return errors.New("node renewal notifications disabled")
			}
		case "node_quota":
			if !cfg.OnNodeQuota {
				return errors.New("node quota notifications disabled")
			}
		case "client_quota":
			if !cfg.OnClientQuota {
				return nil
			}
		case "cert_expiry":
			if !cfg.OnCertExpiry {
				return nil
			}
		case "login_alert":
			if !cfg.OnLoginAlert {
				return nil
			}
		case "reality_watch":
			if !cfg.OnRealityWatch {
				return nil
			}
		}
	}

	var errs []string
	sentAny := false

	if cfg.TelegramEnabled && strings.TrimSpace(cfg.TelegramBotToken) != "" && strings.TrimSpace(cfg.TelegramChatIDs) != "" {
		sentAny = true
		if err := s.sendTelegram(ctx, cfg.TelegramBotToken, cfg.TelegramChatIDs, fmt.Sprintf("[%s]\n%s", title, body)); err != nil {
			errs = append(errs, "telegram: "+err.Error())
		}
	}
	if cfg.WebhookEnabled && strings.TrimSpace(cfg.WebhookURL) != "" {
		sentAny = true
		if err := s.sendWebhook(ctx, cfg.WebhookURL, cfg.WebhookSecret, eventType, title, body); err != nil {
			errs = append(errs, "webhook: "+err.Error())
		}
	}
	if cfg.EmailEnabled && strings.TrimSpace(cfg.SMTPHost) != "" && strings.TrimSpace(cfg.SMTPTo) != "" {
		sentAny = true
		if err := s.sendEmail(ctx, cfg, title, body); err != nil {
			errs = append(errs, "email: "+err.Error())
		}
	}

	if (force || eventType == "node_renewal" || eventType == "node_quota") && !sentAny {
		return errors.New("未启用任何通知通道，请先开启并配置 Telegram、Webhook 或 Email")
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func (s *NotifyService) sendTelegram(ctx context.Context, token, chatIDs, text string) error {
	trimmedToken := strings.TrimSpace(token)
	if err := validateTelegramBotToken(trimmedToken); err != nil {
		return err
	}
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", trimmedToken)
	var errs []string
	for _, rawID := range strings.Split(chatIDs, ",") {
		cid := strings.TrimSpace(rawID)
		if cid == "" {
			continue
		}
		payload, _ := json.Marshal(map[string]any{
			"chat_id": cid,
			"text":    text,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			errs = append(errs, sanitizeTelegramMessage(err.Error()))
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			errs = append(errs, sanitizeTelegramMessage(err.Error()))
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
			errs = append(errs, fmt.Sprintf("chat %s status %d: %s", cid, resp.StatusCode, sanitizeTelegramMessage(strings.TrimSpace(string(b)))))
		}
		resp.Body.Close()
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func (s *NotifyService) sendWebhook(ctx context.Context, targetURL, secret, eventType, title, body string) error {
	if _, err := netutil.ValidateHTTPURL(targetURL, false); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{
		"event":     eventType,
		"title":     title,
		"body":      body,
		"timestamp": time.Now().UTC().UnixMilli(),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(targetURL), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(secret) != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(payload)
		req.Header.Set("X-MCUI-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func sanitizeHeaderValue(v string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(strings.TrimSpace(v))
}

func (s *NotifyService) sendEmail(ctx context.Context, cfg NotificationSettings, subject, body string) error {
	host := strings.TrimSpace(cfg.SMTPHost)
	addr := net.JoinHostPort(host, strconv.Itoa(cfg.SMTPPort))
	from := sanitizeHeaderValue(cfg.SMTPFrom)
	if from == "" {
		from = sanitizeHeaderValue(cfg.SMTPUsername)
	}
	var recipients []string
	for _, r := range strings.Split(cfg.SMTPTo, ",") {
		if t := sanitizeHeaderValue(r); t != "" {
			recipients = append(recipients, t)
		}
	}
	if len(recipients) == 0 {
		return errors.New("smtpTo is empty")
	}

	encodedSubject := mime.QEncoding.Encode("utf-8", sanitizeHeaderValue(subject))
	msg := strings.Join([]string{
		"From: " + from,
		"To: " + strings.Join(recipients, ", "),
		"Subject: " + encodedSubject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		body,
	}, "\r\n")

	var auth smtp.Auth
	if strings.TrimSpace(cfg.SMTPUsername) != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUsername, cfg.SMTPPassword, host)
	}

	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	dialer := netutil.NewSafeDialer(15*time.Second, netutil.IntegrationPolicy())
	var (
		conn net.Conn
		err  error
	)
	useImplicitTLS := cfg.SMTPUseTLS && cfg.SMTPPort == 465
	if useImplicitTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()

	if cfg.SMTPUseTLS && !useImplicitTLS {
		ok, _ := client.Extension("STARTTLS")
		if !ok {
			return errors.New("SMTP server does not support STARTTLS while TLS is enabled")
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if auth != nil {
		if err := client.Auth(auth); err != nil {
			return err
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return err
		}
	}
	wc, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write([]byte(msg)); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return client.Quit()
}
