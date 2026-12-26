// Package config 由環境變數讀取設定。
package config

import (
	"fmt"
	"os"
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
