// Package config 由環境變數讀取設定。
package config

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type Env string

const (
	Dev  Env = "dev"
	UAT  Env = "uat"
	Prod Env = "prod"
)

type Config struct {
	Env             Env
	DatabaseURL     string
	Listen          string
	OpenSearchURL   string
	OpenSearchIndex string
	Timezone        string
	AttachmentDir   string
	CookieSecure    bool
	BaseURL         string
	OpsEmail        string
	BackupExpected  bool

	LDAPURL, LDAPBindDN, LDAPBindPassword, LDAPBaseDN, LDAPUserFilter, LDAPLoginAttr string
	LDAPStartTLS, LDAPAllowPlaintext                                                 bool

	SMTPAddr, SMTPFrom, SMTPUsername, SMTPPassword string
	SMTPAllowPlaintext                             bool

	TokenPublicKey, TokenPrivateKey string
	HQBaseURL, HQServiceToken       string
	HQServiceTokenExpires           string
	// 對總部的負載限制：併發數、每秒請求數、允許執行的時段（HH:MM-HH:MM，空白表示不限）
	HQConcurrency int
	HQRate        float64
	HQWindow      string
	// 回寫總部：預設關閉；VerifiedOps 是正式環境可執行的操作類型
	HQWrite       bool
	HQVerifiedOps []string
}

func get(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func getBool(k string, def bool) bool {
	v, err := strconv.ParseBool(get(k, ""))
	if err != nil {
		return def
	}
	return v
}

var window = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d-([01]\d|2[0-3]):[0-5]\d$`)

// Load 讀取設定並檢查必填值。
func Load() (Config, error) {
	c := Config{
		Env:             Env(get("OHJ_ENV", "dev")),
		DatabaseURL:     get("OHJ_DATABASE_URL", ""),
		Listen:          get("OHJ_LISTEN", ":8080"),
		OpenSearchURL:   get("OHJ_OPENSEARCH_URL", ""),
		OpenSearchIndex: get("OHJ_OPENSEARCH_INDEX", "ohj-issues"),
		Timezone:        get("OHJ_TIMEZONE", "Asia/Taipei"),
		AttachmentDir:   get("OHJ_ATTACHMENT_DIR", "./data/attachments"),
		CookieSecure:    getBool("OHJ_COOKIE_SECURE", true),
		BaseURL:         strings.TrimRight(get("OHJ_BASE_URL", "http://localhost:8080"), "/"),
		OpsEmail:        get("OHJ_OPS_EMAIL", ""),
		BackupExpected:  getBool("OHJ_BACKUP_EXPECTED", false),

		LDAPURL:            get("OHJ_LDAP_URL", ""),
		LDAPBindDN:         get("OHJ_LDAP_BIND_DN", ""),
		LDAPBindPassword:   os.Getenv("OHJ_LDAP_BIND_PASSWORD"),
		LDAPBaseDN:         get("OHJ_LDAP_BASE_DN", ""),
		LDAPUserFilter:     get("OHJ_LDAP_USER_FILTER", "(&(objectClass=user)(sAMAccountName=%s))"),
		LDAPLoginAttr:      get("OHJ_LDAP_LOGIN_ATTR", "sAMAccountName"),
		LDAPStartTLS:       getBool("OHJ_LDAP_STARTTLS", false),
		LDAPAllowPlaintext: getBool("OHJ_LDAP_ALLOW_PLAINTEXT", false),

		SMTPAddr:           get("OHJ_SMTP_ADDR", ""),
		SMTPFrom:           get("OHJ_SMTP_FROM", "oh-my-jira@localhost"),
		SMTPUsername:       get("OHJ_SMTP_USERNAME", ""),
		SMTPPassword:       os.Getenv("OHJ_SMTP_PASSWORD"),
		SMTPAllowPlaintext: getBool("OHJ_SMTP_ALLOW_PLAINTEXT", false),

		TokenPublicKey:        get("OHJ_TOKEN_PUBLIC_KEY", ""),
		TokenPrivateKey:       get("OHJ_TOKEN_PRIVATE_KEY", ""),
		HQBaseURL:             strings.TrimRight(get("OHJ_HQ_BASE_URL", ""), "/"),
		HQServiceToken:        os.Getenv("OHJ_HQ_SERVICE_TOKEN"),
		HQServiceTokenExpires: get("OHJ_HQ_SERVICE_TOKEN_EXPIRES", ""),
	}
	var err error
	if c.HQConcurrency, err = strconv.Atoi(get("OHJ_HQ_CONCURRENCY", "2")); err != nil || c.HQConcurrency < 1 || c.HQConcurrency > 10 {
		return c, fmt.Errorf("OHJ_HQ_CONCURRENCY 必須是 1 到 10")
	}
	if c.HQRate, err = strconv.ParseFloat(get("OHJ_HQ_RATE", "2"), 64); err != nil || c.HQRate <= 0 || c.HQRate > 100 {
		return c, fmt.Errorf("OHJ_HQ_RATE 必須大於 0 且不超過 100")
	}
	c.HQWindow = get("OHJ_HQ_WINDOW", "")
	if c.HQWindow != "" && !window.MatchString(c.HQWindow) {
		return c, fmt.Errorf("OHJ_HQ_WINDOW 格式為 HH:MM-HH:MM")
	}
	c.HQWrite = getBool("OHJ_HQ_WRITE", false)
	for _, op := range strings.Split(get("OHJ_HQ_VERIFIED_OPS", ""), ",") {
		switch op = strings.TrimSpace(op); op {
		case "":
		case "create", "update", "comment", "transition":
			c.HQVerifiedOps = append(c.HQVerifiedOps, op)
		default:
			return c, fmt.Errorf("OHJ_HQ_VERIFIED_OPS 含無法辨識的操作 %q", op)
		}
	}
	switch c.Env {
	case Dev, UAT, Prod:
	default:
		return c, fmt.Errorf("OHJ_ENV 必須是 dev、uat 或 prod，實得 %q", c.Env)
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("缺少 OHJ_DATABASE_URL")
	}
	return c, nil
}
