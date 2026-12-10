// Package mailx, SMTP ile düz metin e-posta gönderir (STARTTLS, örtük TLS ya da şifresiz). Paylaşılan pakettir: api ve sso servisleri kullanır.
package mailx

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"
)

type Config struct {
	Host, Port, User, Pass, From string
	// Mode: "starttls" (587), "tls" (465, örtük TLS) ya da "none".
	Mode string
}

type SMTP struct{ cfg Config }

func New(cfg Config) *SMTP {
	if cfg.Port == "" {
		cfg.Port = "587"
	}
	if cfg.Mode == "" {
		if cfg.Port == "465" {
			cfg.Mode = "tls"
		} else {
			cfg.Mode = "starttls"
		}
	}
	return &SMTP{cfg: cfg}
}

func (s *SMTP) Configured() bool { return s != nil && s.cfg.Host != "" && s.cfg.From != "" }

func (s *SMTP) Send(ctx context.Context, to, subject, body string) error {
	if !s.Configured() {
		return fmt.Errorf("SMTP yapılandırılmamış")
	}
	done := make(chan error, 1)
	go func() { done <- s.send(to, subject, body) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(30 * time.Second):
		return fmt.Errorf("SMTP zaman aşımı")
	}
}

func (s *SMTP) send(to, subject, body string) error {
	addr := net.JoinHostPort(s.cfg.Host, s.cfg.Port)
	var c *smtp.Client
	var err error
	if s.cfg.Mode == "tls" {
		conn, derr := tls.DialWithDialer(&net.Dialer{Timeout: 15 * time.Second}, "tcp", addr, &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12})
		if derr != nil {
			return derr
		}
		c, err = smtp.NewClient(conn, s.cfg.Host)
	} else {
		conn, derr := net.DialTimeout("tcp", addr, 15*time.Second)
		if derr != nil {
			return derr
		}
		c, err = smtp.NewClient(conn, s.cfg.Host)
	}
	if err != nil {
		return err
	}
	defer c.Close()
	if s.cfg.Mode == "starttls" {
		if err := c.StartTLS(&tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if s.cfg.User != "" {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.User, s.cfg.Pass, s.cfg.Host)); err != nil {
			return err
		}
	}
	from := s.cfg.From
	if i := strings.Index(from, "<"); i >= 0 {
		from = strings.Trim(from[i:], "<> ")
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	msg := "From: " + s.cfg.From + "\r\nTo: " + to + "\r\nSubject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\nDate: " + time.Now().Format(time.RFC1123Z) +
		"\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + wrap76(base64.StdEncoding.EncodeToString([]byte(body)))
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func wrap76(s string) string {
	var b strings.Builder
	for len(s) > 76 {
		b.WriteString(s[:76] + "\r\n")
		s = s[76:]
	}
	b.WriteString(s + "\r\n")
	return b.String()
}
