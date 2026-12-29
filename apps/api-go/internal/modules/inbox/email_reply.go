package inbox

import (
	"context"
	"crypto/tls"
	"fmt"
	"html"
	"net"
	"net/netip"
	"net/smtp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/platform/safehttp"
	"github.com/orbito/api-go/internal/shared/apperror"
	"github.com/orbito/api-go/internal/shared/sanitize"
)

func stripMIMECRLF(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(s)
}

func resolveSafeMailAddr(ctx context.Context, host string, port int) (string, error) {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" || port <= 0 || port > 65535 {
		return "", fmt.Errorf("invalid mail server host or port")
	}
	if ip, err := netip.ParseAddr(trimmed); err == nil {
		if safehttp.IsPrivateIP(ip) {
			return "", fmt.Errorf("private or loopback mail server addresses are not permitted")
		}
		return net.JoinHostPort(ip.Unmap().String(), fmt.Sprintf("%d", port)), nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, trimmed)
	if err != nil || len(addrs) == 0 {
		return "", fmt.Errorf("failed to resolve mail server hostname")
	}
	for _, a := range addrs {
		ip, ok := netip.AddrFromSlice(a.IP)
		if !ok || safehttp.IsPrivateIP(ip) {
			return "", fmt.Errorf("mail server resolves to a non-public IP address")
		}
	}
	return net.JoinHostPort(addrs[0].IP.String(), fmt.Sprintf("%d", port)), nil
}

func (s *service) SendCommentAsEmail(ctx context.Context, commentID uuid.UUID) (map[string]any, error) {
	rc, err := s.repo.GetCommentReplyContext(ctx, commentID)
	if err != nil {
		return nil, fmt.Errorf("load comment reply context: %w", err)
	}
	if rc == nil {
		return nil, apperror.NotFound("Comment not found")
	}
	if !rc.AllowEmailReplies {
		return nil, apperror.BadRequest("Email replies are not enabled for this task")
	}
	if rc.SentAsEmail {
		return nil, apperror.BadRequest("Comment has already been sent as email")
	}
	if !rc.AccountID.Valid || !rc.SmtpHost.Valid {
		return nil, apperror.BadRequest("No email account configured for this inbox")
	}
	if !rc.OrigFromEmail.Valid || rc.OrigFromEmail.String == "" {
		return nil, apperror.BadRequest("Task has no originating email recipient to reply to")
	}

	smtpPass := rc.SmtpPassword.String
	if s.crypto != nil && smtpPass != "" {
		smtpPass = s.crypto.Decrypt(smtpPass)
	}

	msgID := fmt.Sprintf("<%s@orbito>", uuid.NewString())
	recipients := []string{rc.OrigFromEmail.String}
	subject := "Re: " + rc.OrigSubject.String
	safeBody := sanitize.HTML(rc.Content)
	if rc.EmailSignature.Valid && rc.EmailSignature.String != "" {
		safeBody += "<br><br>" + html.EscapeString(rc.EmailSignature.String)
	}

	mime := buildReplyMIME(rc, msgID, recipients, subject, safeBody)
	port := int32(587)
	if rc.SmtpPort.Valid && rc.SmtpPort.Int32 > 0 {
		port = rc.SmtpPort.Int32
	}
	if sendErr := sendSMTPMessage(
		rc.SmtpHost.String, port, rc.SmtpUsername.String, smtpPass,
		rc.SmtpServername.String, rc.SmtpRequireTls.Bool,
		rc.AccountEmail.String, recipients, mime,
	); sendErr != nil {
		return nil, apperror.BadRequest("Failed to send email: " + sendErr.Error())
	}

	_ = s.repo.MarkCommentSentAsEmail(ctx, commentID, msgID, recipients)
	return map[string]any{
		"message":    "Comment sent as email successfully",
		"success":    true,
		"messageId":  msgID,
		"recipients": recipients,
	}, nil
}

func (s *service) TestEmailConfiguration(ctx context.Context, accountID uuid.UUID) (map[string]any, error) {
	acct, err := s.repo.GetEmailAccountByID(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("load email account: %w", err)
	}
	if acct == nil {
		return nil, apperror.NotFound("Email account not found")
	}

	imapPass := acct.ImapPassword.String
	if s.crypto != nil && imapPass != "" {
		imapPass = s.crypto.Decrypt(imapPass)
	}
	imapPort := 993
	if acct.ImapPort.Valid && acct.ImapPort.Int32 > 0 {
		imapPort = int(acct.ImapPort.Int32)
	}

	imapOK := false
	var imapErrStr string
	client, iErr := s.imapDial(acct.ImapHost.String, imapPort, acct.ImapUsername.String, imapPass, acct.ImapServername.String, acct.ImapUseSsl, acct.ImapTlsRejectUnauthorized)
	if iErr != nil {
		imapErrStr = iErr.Error()
	} else {
		imapOK = true
		_ = client.Close()
	}

	smtpOK := false
	var smtpErrStr string
	if !acct.SmtpHost.Valid || strings.TrimSpace(acct.SmtpHost.String) == "" {
		smtpErrStr = "SMTP host is not configured"
	} else {
		smtpPass := acct.SmtpPassword.String
		if s.crypto != nil && smtpPass != "" {
			smtpPass = s.crypto.Decrypt(smtpPass)
		}
		smtpPort := int32(587)
		if acct.SmtpPort.Valid && acct.SmtpPort.Int32 > 0 {
			smtpPort = acct.SmtpPort.Int32
		}
		if sErr := probeSMTPConnection(ctx, acct.SmtpHost.String, smtpPort, acct.SmtpUsername.String, smtpPass, acct.SmtpServername.String, acct.SmtpRequireTls); sErr != nil {
			smtpErrStr = sErr.Error()
		} else {
			smtpOK = true
		}
	}
	return map[string]any{
		"imap": map[string]any{"success": imapOK, "error": imapErrStr},
		"smtp": map[string]any{"success": smtpOK, "error": smtpErrStr},
	}, nil
}

func buildReplyMIME(rc *sqlc.GetCommentEmailReplyContextRow, msgID string, recipients []string, subject, bodyHTML string) []byte {
	acctEmail := strings.TrimSpace(stripMIMECRLF(rc.AccountEmail.String))
	from := acctEmail
	if rc.AccountDisplayName.Valid && rc.AccountDisplayName.String != "" {
		safeName := strings.ReplaceAll(stripMIMECRLF(rc.AccountDisplayName.String), `"`, "")
		from = fmt.Sprintf(`"%s" <%s>`, safeName, acctEmail)
	}
	safeRecipients := make([]string, 0, len(recipients))
	for _, r := range recipients {
		if cleaned := strings.TrimSpace(stripMIMECRLF(r)); cleaned != "" {
			safeRecipients = append(safeRecipients, cleaned)
		}
	}
	headers := []string{
		"From: " + from,
		"To: " + strings.Join(safeRecipients, ", "),
		"Subject: " + stripMIMECRLF(subject),
		"Message-ID: " + stripMIMECRLF(msgID),
		"MIME-Version: 1.0",
		"Content-Type: text/html; charset=utf-8",
	}
	if rc.OrigMessageID.Valid && rc.OrigMessageID.String != "" {
		headers = append(headers, "In-Reply-To: <"+strings.Trim(stripMIMECRLF(rc.OrigMessageID.String), "<>")+">")
	}
	return []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + bodyHTML)
}

func dialSafeSMTP(ctx context.Context, host string, port int32, user, pass, servername string, requireTLS bool) (*smtp.Client, error) {
	pinnedAddr, err := resolveSafeMailAddr(ctx, host, int(port))
	if err != nil {
		return nil, err
	}
	sni := strings.TrimSpace(servername)
	if sni == "" {
		sni = strings.TrimSpace(host)
	}
	tlsCfg := &tls.Config{ServerName: sni, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", pinnedAddr)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to SMTP server")
	}
	c, err := smtp.NewClient(conn, sni)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("SMTP handshake failed")
	}
	if ok, _ := c.Extension("STARTTLS"); ok || requireTLS {
		if tErr := c.StartTLS(tlsCfg); tErr != nil {
			_ = c.Close()
			return nil, fmt.Errorf("SMTP STARTTLS negotiation failed")
		}
	}
	if user != "" && pass != "" {
		if aErr := c.Auth(smtp.PlainAuth("", user, pass, sni)); aErr != nil {
			_ = c.Close()
			return nil, fmt.Errorf("SMTP authentication failed")
		}
	}
	return c, nil
}

func probeSMTPConnection(ctx context.Context, host string, port int32, user, pass, servername string, requireTLS bool) error {
	c, err := dialSafeSMTP(ctx, host, port, user, pass, servername, requireTLS)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	return c.Quit()
}

func sendSMTPMessage(host string, port int32, user, pass, servername string, requireTLS bool, from string, to []string, msg []byte) error {
	c, err := dialSafeSMTP(context.Background(), host, port, user, pass, servername, requireTLS)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if mErr := c.Mail(stripMIMECRLF(from)); mErr != nil {
		return mErr
	}
	for _, rcpt := range to {
		if rErr := c.Rcpt(stripMIMECRLF(rcpt)); rErr != nil {
			return rErr
		}
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, wErr := wc.Write(msg); wErr != nil {
		return wErr
	}
	if cErr := wc.Close(); cErr != nil {
		return cErr
	}
	return c.Quit()
}
