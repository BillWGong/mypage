package mailer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// JMAP is a minimal JMAP (RFC 8620/8621) client used by the BillW Mail module
// to talk to the self-hosted Stalwart server on loopback.
type JMAP struct {
	SessionURL string
	User       string
	Password   string
	Client     *http.Client
	Now        func() time.Time

	mu      sync.Mutex
	session *jmapSession
	expires time.Time
}

type jmapSession struct {
	Capabilities    map[string]any         `json:"capabilities"`
	Accounts        map[string]jmapAccount `json:"accounts"`
	PrimaryAccounts map[string]string      `json:"primaryAccounts"`
	APIURL          string                 `json:"apiUrl"`
	DownloadURL     string                 `json:"downloadUrl"`
	UploadURL       string                 `json:"uploadUrl"`
	State           string                 `json:"state"`
}

type jmapAccount struct {
	Name                string         `json:"name"`
	IsPersonal          bool           `json:"isPersonal"`
	AccountCapabilities map[string]any `json:"accountCapabilities"`
}

const (
	capCore       = "urn:ietf:params:jmap:core"
	capMail       = "urn:ietf:params:jmap:mail"
	capSubmission = "urn:ietf:params:jmap:submission"
)

func NewJMAP(sessionURL, user, password string) *JMAP {
	return &JMAP{
		SessionURL: strings.TrimSpace(sessionURL),
		User:       user,
		Password:   password,
		Now:        time.Now,
		Client: &http.Client{
			Timeout: 25 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (j *JMAP) authHeader() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(j.User+":"+j.Password))
}

func (j *JMAP) Session(ctx context.Context) (*jmapSession, error) {
	if j == nil || j.SessionURL == "" || j.Password == "" {
		return nil, errors.New("jmap_not_configured")
	}
	j.mu.Lock()
	if j.session != nil && j.Now().Before(j.expires) {
		s := j.session
		j.mu.Unlock()
		return s, nil
	}
	j.mu.Unlock()

	candidates := []string{j.SessionURL}
	if !strings.HasSuffix(j.SessionURL, "/session") {
		candidates = append(candidates, strings.TrimRight(j.SessionURL, "/")+"/session")
	}
	var lastErr error
	for _, candidate := range candidates {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, candidate, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Authorization", j.authHeader())
		req.Header.Set("Accept", "application/json")
		resp, err := j.Client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("jmap session status %d", resp.StatusCode)
			continue
		}
		var sess jmapSession
		if err := json.Unmarshal(body, &sess); err != nil {
			lastErr = err
			continue
		}
		if sess.APIURL == "" {
			lastErr = errors.New("jmap session missing apiUrl")
			continue
		}
		j.mu.Lock()
		j.session = &sess
		j.expires = j.Now().Add(10 * time.Minute)
		j.mu.Unlock()
		return &sess, nil
	}
	if lastErr == nil {
		lastErr = errors.New("jmap session unavailable")
	}
	return nil, lastErr
}

func (j *JMAP) accountID(sess *jmapSession) string {
	if id, ok := sess.PrimaryAccounts[capMail]; ok && id != "" {
		return id
	}
	for id, acc := range sess.Accounts {
		if _, ok := acc.AccountCapabilities[capMail]; ok {
			return id
		}
	}
	for id := range sess.Accounts {
		return id
	}
	return ""
}

type methodResponse struct {
	Name string
	Args json.RawMessage
}

func (j *JMAP) call(ctx context.Context, using []string, calls [][]any) ([]methodResponse, error) {
	res, err := j.callOn(ctx, using, calls)
	if err != nil {
		// Session state may have changed; retry once with a fresh session.
		j.mu.Lock()
		j.session = nil
		j.mu.Unlock()
		return j.callOn(ctx, using, calls)
	}
	return res, nil
}

func (j *JMAP) callOn(ctx context.Context, using []string, calls [][]any) ([]methodResponse, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(map[string]any{"using": using, "methodCalls": calls})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sess.APIURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", j.authHeader())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := j.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jmap api status %d", resp.StatusCode)
	}
	var parsed struct {
		MethodResponses [][]json.RawMessage `json:"methodResponses"`
		Type            string              `json:"type"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if parsed.Type == "urn:ietf:params:jmap:error:notRequest" || parsed.Type == "urn:ietf:params:jmap:error:unknownMethod" {
		return nil, errors.New("jmap request rejected")
	}
	out := make([]methodResponse, 0, len(parsed.MethodResponses))
	for _, item := range parsed.MethodResponses {
		if len(item) < 2 {
			continue
		}
		var name string
		if err := json.Unmarshal(item[0], &name); err != nil {
			continue
		}
		out = append(out, methodResponse{Name: name, Args: item[1]})
	}
	return out, nil
}

func responseError(resp methodResponse) error {
	if resp.Name != "error" {
		return nil
	}
	var e struct {
		Type        string `json:"type"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(resp.Args, &e)
	if e.Description != "" {
		return fmt.Errorf("jmap %s: %s", e.Type, e.Description)
	}
	return fmt.Errorf("jmap error: %s", e.Type)
}

// ---- Mailboxes --------------------------------------------------------------

type Mailbox struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	ParentID     string `json:"parentId"`
	SortOrder    int    `json:"sortOrder"`
	TotalEmails  int    `json:"totalEmails"`
	UnreadEmails int    `json:"unreadEmails"`
}

func (j *JMAP) Mailboxes(ctx context.Context) ([]Mailbox, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return nil, err
	}
	acc := j.accountID(sess)
	res, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Mailbox/get", map[string]any{"accountId": acc, "ids": nil}, "m0"},
	})
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, errors.New("empty jmap response")
	}
	if err := responseError(res[0]); err != nil {
		return nil, err
	}
	var payload struct {
		List []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Role         string `json:"role"`
			ParentID     string `json:"parentId"`
			SortOrder    int    `json:"sortOrder"`
			TotalEmails  int    `json:"totalEmails"`
			UnreadEmails int    `json:"unreadEmails"`
		} `json:"list"`
	}
	if err := json.Unmarshal(res[0].Args, &payload); err != nil {
		return nil, err
	}
	out := make([]Mailbox, 0, len(payload.List))
	for _, m := range payload.List {
		out = append(out, Mailbox{ID: m.ID, Name: m.Name, Role: m.Role, ParentID: m.ParentID, SortOrder: m.SortOrder, TotalEmails: m.TotalEmails, UnreadEmails: m.UnreadEmails})
	}
	return out, nil
}

func findMailbox(list []Mailbox, role string) string {
	for _, m := range list {
		if m.Role == role {
			return m.ID
		}
	}
	return ""
}

// ---- Email listing and reading ----------------------------------------------

type Address struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type EmailSummary struct {
	ID            string          `json:"id"`
	ThreadID      string          `json:"threadId"`
	Subject       string          `json:"subject"`
	From          []Address       `json:"from"`
	To            []Address       `json:"to"`
	ReceivedAt    int64           `json:"receivedAt"`
	Preview       string          `json:"preview"`
	Keywords      map[string]bool `json:"keywords"`
	Size          int64           `json:"size"`
	HasAttachment bool            `json:"hasAttachment"`
}

type EmailDetail struct {
	EmailSummary
	Cc          []Address         `json:"cc"`
	Bcc         []Address         `json:"bcc"`
	MessageID   string            `json:"messageId"`
	InReplyTo   []string          `json:"inReplyTo"`
	References  []string          `json:"references"`
	HTML        string            `json:"html"`
	Text        string            `json:"text"`
	Attachments []EmailAttachment `json:"attachments"`
	IsDraft     bool              `json:"isDraft"`
}

type EmailAttachment struct {
	PartID      string `json:"partId"`
	BlobID      string `json:"blobId"`
	Name        string `json:"name"`
	ContentType string `json:"type"`
	Size        int64  `json:"size"`
	CID         string `json:"cid,omitempty"`
}

type EmailPage struct {
	Items    []EmailSummary `json:"items"`
	Total    int            `json:"total"`
	Position int            `json:"position"`
}

func parseJMAPTime(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05Z", "2006-01-02T15:04:05.000Z"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Unix()
		}
	}
	return 0
}

func (j *JMAP) ListEmails(ctx context.Context, mailboxID, textQuery string, limit, position int) (*EmailPage, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return nil, err
	}
	acc := j.accountID(sess)
	if limit < 1 || limit > 100 {
		limit = 30
	}
	if position < 0 {
		position = 0
	}
	filter := map[string]any{"inMailbox": mailboxID}
	if strings.TrimSpace(textQuery) != "" {
		q := strings.TrimSpace(textQuery)
		if len(q) > 200 {
			q = q[:200]
		}
		filter["text"] = q
	}
	queryArgs := map[string]any{
		"accountId": acc, "filter": filter,
		"sort":  []map[string]any{{"property": "receivedAt", "isAscending": false}},
		"limit": limit, "position": position, "calculateTotal": true,
	}
	res, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Email/query", queryArgs, "q0"},
	})
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, errors.New("empty jmap response")
	}
	if err := responseError(res[0]); err != nil {
		return nil, err
	}
	var qr struct {
		IDs   []string `json:"ids"`
		Total int      `json:"total"`
	}
	if err := json.Unmarshal(res[0].Args, &qr); err != nil {
		return nil, err
	}
	page := &EmailPage{Items: []EmailSummary{}, Total: qr.Total, Position: position}
	if len(qr.IDs) == 0 {
		return page, nil
	}
	getRes, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Email/get", map[string]any{
			"accountId": acc, "ids": qr.IDs,
			"properties": []string{"id", "threadId", "subject", "from", "to", "receivedAt", "preview", "keywords", "size", "hasAttachment"},
		}, "g0"},
	})
	if err != nil {
		return nil, err
	}
	if len(getRes) == 0 {
		return page, nil
	}
	if err := responseError(getRes[0]); err != nil {
		return nil, err
	}
	var gr struct {
		List []struct {
			ID            string          `json:"id"`
			ThreadID      string          `json:"threadId"`
			Subject       string          `json:"subject"`
			From          []Address       `json:"from"`
			To            []Address       `json:"to"`
			ReceivedAt    string          `json:"receivedAt"`
			Preview       string          `json:"preview"`
			Keywords      map[string]bool `json:"keywords"`
			Size          int64           `json:"size"`
			HasAttachment bool            `json:"hasAttachment"`
		} `json:"list"`
	}
	if err := json.Unmarshal(getRes[0].Args, &gr); err != nil {
		return nil, err
	}
	byID := map[string]EmailSummary{}
	for _, e := range gr.List {
		item := EmailSummary{
			ID: e.ID, ThreadID: e.ThreadID, Subject: e.Subject, From: e.From, To: e.To,
			ReceivedAt: parseJMAPTime(e.ReceivedAt), Preview: e.Preview, Keywords: e.Keywords,
			Size: e.Size, HasAttachment: e.HasAttachment,
		}
		byID[e.ID] = item
	}
	for _, id := range qr.IDs {
		if item, ok := byID[id]; ok {
			page.Items = append(page.Items, item)
		}
	}
	return page, nil
}

func (j *JMAP) GetEmail(ctx context.Context, id string) (*EmailDetail, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return nil, err
	}
	acc := j.accountID(sess)
	res, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Email/get", map[string]any{
			"accountId": acc, "ids": []string{id},
			"properties": []string{"id", "threadId", "subject", "from", "to", "cc", "bcc", "receivedAt", "preview",
				"keywords", "size", "hasAttachment", "textBody", "htmlBody", "bodyValues", "attachments",
				"messageId", "inReplyTo", "references"},
			"fetchTextBodyValues": true, "fetchHTMLBodyValues": true, "maxBodyValueBytes": 300000,
		}, "g0"},
	})
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, errors.New("empty jmap response")
	}
	if err := responseError(res[0]); err != nil {
		return nil, err
	}
	var gr struct {
		List []struct {
			ID            string          `json:"id"`
			ThreadID      string          `json:"threadId"`
			Subject       string          `json:"subject"`
			From          []Address       `json:"from"`
			To            []Address       `json:"to"`
			Cc            []Address       `json:"cc"`
			Bcc           []Address       `json:"bcc"`
			ReceivedAt    string          `json:"receivedAt"`
			Preview       string          `json:"preview"`
			Keywords      map[string]bool `json:"keywords"`
			Size          int64           `json:"size"`
			HasAttachment bool            `json:"hasAttachment"`
			MessageID     []string        `json:"messageId"`
			InReplyTo     []string        `json:"inReplyTo"`
			References    []string        `json:"references"`
			TextBody      []struct {
				PartID string `json:"partId"`
				Type   string `json:"type"`
			} `json:"textBody"`
			HTMLBody []struct {
				PartID string `json:"partId"`
				Type   string `json:"type"`
			} `json:"htmlBody"`
			BodyValues map[string]struct {
				Value             string `json:"value"`
				IsEncodingProblem bool   `json:"isEncodingProblem"`
				IsTruncated       bool   `json:"isTruncated"`
			} `json:"bodyValues"`
			Attachments []struct {
				PartID      string `json:"partId"`
				BlobID      string `json:"blobId"`
				Name        string `json:"name"`
				Type        string `json:"type"`
				Size        int64  `json:"size"`
				Disposition string `json:"disposition"`
				CID         string `json:"cid"`
			} `json:"attachments"`
		} `json:"list"`
	}
	if err := json.Unmarshal(res[0].Args, &gr); err != nil {
		return nil, err
	}
	if len(gr.List) == 0 {
		return nil, errors.New("email not found")
	}
	e := gr.List[0]
	detail := &EmailDetail{
		EmailSummary: EmailSummary{
			ID: e.ID, ThreadID: e.ThreadID, Subject: e.Subject, From: e.From, To: e.To,
			ReceivedAt: parseJMAPTime(e.ReceivedAt), Preview: e.Preview, Keywords: e.Keywords,
			Size: e.Size, HasAttachment: e.HasAttachment,
		},
		Cc: e.Cc, Bcc: e.Bcc, InReplyTo: e.InReplyTo, References: e.References,
		IsDraft: e.Keywords["$draft"],
	}
	if len(e.MessageID) > 0 {
		detail.MessageID = e.MessageID[0]
	}
	var textContent, htmlContent string
	for _, part := range e.TextBody {
		if bv, ok := e.BodyValues[part.PartID]; ok {
			textContent += bv.Value
		}
	}
	for _, part := range e.HTMLBody {
		if bv, ok := e.BodyValues[part.PartID]; ok {
			htmlContent += bv.Value
		}
	}
	detail.Text = sanitizeText(textContent)
	if htmlContent != "" {
		detail.HTML = SanitizeEmailHTML(htmlContent)
	} else if textContent != "" {
		detail.HTML = "<pre style=\"white-space:pre-wrap;font-family:inherit;\">" + escapeHTMLBasic(textContent) + "</pre>"
	}
	for _, a := range e.Attachments {
		detail.Attachments = append(detail.Attachments, EmailAttachment{
			PartID: a.PartID, BlobID: a.BlobID, Name: a.Name, ContentType: a.Type, Size: a.Size, CID: a.CID,
		})
	}
	if detail.Attachments == nil {
		detail.Attachments = []EmailAttachment{}
	}
	return detail, nil
}

func sanitizeText(s string) string {
	// Strip control characters except newline and tab; limit size.
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= 32 {
			return r
		}
		return -1
	}, s)
	if len(s) > 300000 {
		s = s[:300000]
	}
	return s
}

func escapeHTMLBasic(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

// ---- Mutations --------------------------------------------------------------

func (j *JMAP) SetEmailUpdate(ctx context.Context, id string, patch map[string]any) error {
	sess, err := j.Session(ctx)
	if err != nil {
		return err
	}
	acc := j.accountID(sess)
	res, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Email/set", map[string]any{"accountId": acc, "update": map[string]any{id: patch}}, "u0"},
	})
	if err != nil {
		return err
	}
	if len(res) == 0 {
		return errors.New("empty jmap response")
	}
	if err := responseError(res[0]); err != nil {
		return err
	}
	var sr struct {
		NotUpdated map[string]any `json:"notUpdated"`
	}
	_ = json.Unmarshal(res[0].Args, &sr)
	if len(sr.NotUpdated) > 0 {
		return errors.New("jmap update rejected")
	}
	return nil
}

func (j *JMAP) MarkEmail(ctx context.Context, id string, read bool) error {
	val := any(true)
	if !read {
		val = nil
	}
	return j.SetEmailUpdate(ctx, id, map[string]any{"keywords/$seen": val})
}

func (j *JMAP) MoveEmail(ctx context.Context, id, destinationID string) error {
	return j.SetEmailUpdate(ctx, id, map[string]any{"mailboxIds": map[string]bool{destinationID: true}})
}

func (j *JMAP) DestroyEmail(ctx context.Context, id string) error {
	sess, err := j.Session(ctx)
	if err != nil {
		return err
	}
	acc := j.accountID(sess)
	res, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Email/set", map[string]any{"accountId": acc, "destroy": []string{id}}, "d0"},
	})
	if err != nil {
		return err
	}
	if len(res) > 0 {
		return responseError(res[0])
	}
	return nil
}

// ---- Identities and sending -------------------------------------------------

type Identity struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Email   string    `json:"email"`
	ReplyTo []Address `json:"replyTo,omitempty"`
}

func (j *JMAP) Identities(ctx context.Context) ([]Identity, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return nil, err
	}
	acc := j.accountID(sess)
	res, err := j.call(ctx, []string{capCore, capSubmission}, [][]any{
		{"Identity/get", map[string]any{"accountId": acc, "ids": nil}, "i0"},
	})
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, errors.New("empty jmap response")
	}
	if err := responseError(res[0]); err != nil {
		return nil, err
	}
	var payload struct {
		List []Identity `json:"list"`
	}
	if err := json.Unmarshal(res[0].Args, &payload); err != nil {
		return nil, err
	}
	return payload.List, nil
}

type OutgoingAttachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

type OutgoingEmail struct {
	FromName    string
	FromEmail   string
	To          []Address
	Cc          []Address
	Bcc         []Address
	Subject     string
	Text        string
	HTML        string
	Attachments []OutgoingAttachment
	InReplyTo   string
	References  []string
	IdentityID  string
	DraftID     string
	SaveAsDraft bool
}

func (j *JMAP) UploadBlob(ctx context.Context, filename, contentType string, data []byte) (string, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return "", err
	}
	acc := j.accountID(sess)
	if sess.UploadURL == "" {
		return "", errors.New("jmap upload unavailable")
	}
	uploadURL := sess.UploadURL
	if strings.Contains(uploadURL, "{accountId}") {
		uploadURL = strings.ReplaceAll(uploadURL, "{accountId}", url.PathEscape(acc))
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, strings.ReplaceAll(filename, `"`, "")))
	hdr.Set("Content-Type", contentType)
	part, err := mw.CreatePart(hdr)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := mw.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", j.authHeader())
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := j.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("blob upload status %d", resp.StatusCode)
	}
	var out struct {
		BlobID string `json:"blobId"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.BlobID == "" {
		return "", errors.New("blob upload failed")
	}
	return out.BlobID, nil
}

// DownloadBlob fetches an attachment blob (max 10 MB).
func (j *JMAP) DownloadBlob(ctx context.Context, blobID, name, contentType string) ([]byte, string, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return nil, "", err
	}
	acc := j.accountID(sess)
	if sess.DownloadURL == "" {
		return nil, "", errors.New("jmap download unavailable")
	}
	if name == "" {
		name = "attachment"
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	u := sess.DownloadURL
	u = strings.ReplaceAll(u, "{accountId}", url.PathEscape(acc))
	u = strings.ReplaceAll(u, "{blobId}", url.PathEscape(blobID))
	u = strings.ReplaceAll(u, "{name}", url.PathEscape(name))
	u = strings.ReplaceAll(u, "{type}", url.QueryEscape(contentType))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", j.authHeader())
	resp, err := j.Client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("blob download status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > 10<<20 {
		return nil, "", errors.New("attachment too large")
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = contentType
	}
	return data, ct, nil
}

func buildEmailObject(out OutgoingEmail, mailboxID string, upload func(name, ctype string, data []byte) (string, error)) (map[string]any, error) {
	obj := map[string]any{
		"mailboxIds": map[string]bool{mailboxID: true},
		"keywords":   map[string]bool{"$seen": true},
		"from":       []map[string]string{{"name": out.FromName, "email": out.FromEmail}},
		"subject":    out.Subject,
		"textBody":   []map[string]string{{"partId": "1", "type": "text/plain"}},
		"htmlBody":   []map[string]string{{"partId": "2", "type": "text/html"}},
		"bodyValues": map[string]map[string]any{
			"1": {"value": out.Text},
			"2": {"value": out.HTML},
		},
	}
	if out.SaveAsDraft {
		obj["keywords"] = map[string]bool{"$draft": true, "$seen": true}
	}
	if len(out.To) > 0 {
		obj["to"] = out.To
	}
	if len(out.Cc) > 0 {
		obj["cc"] = out.Cc
	}
	if len(out.Bcc) > 0 {
		obj["bcc"] = out.Bcc
	}
	if out.InReplyTo != "" {
		obj["inReplyTo"] = []string{out.InReplyTo}
		refs := append([]string{}, out.References...)
		if len(refs) == 0 {
			refs = []string{out.InReplyTo}
		}
		obj["references"] = refs
	}
	if len(out.Attachments) > 0 {
		atts := make([]map[string]any, 0, len(out.Attachments))
		for _, a := range out.Attachments {
			blobID, err := upload(a.Filename, a.ContentType, a.Data)
			if err != nil {
				return nil, err
			}
			atts = append(atts, map[string]any{
				"blobId": blobID, "type": a.ContentType, "name": a.Filename, "disposition": "attachment",
			})
		}
		obj["attachments"] = atts
	}
	return obj, nil
}

func (j *JMAP) createEmail(ctx context.Context, obj map[string]any) (string, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return "", err
	}
	acc := j.accountID(sess)
	res, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Email/set", map[string]any{"accountId": acc, "create": map[string]any{"e1": obj}}, "c0"},
	})
	if err != nil {
		return "", err
	}
	if len(res) == 0 {
		return "", errors.New("empty jmap response")
	}
	if err := responseError(res[0]); err != nil {
		return "", err
	}
	var sr struct {
		Created map[string]struct {
			ID string `json:"id"`
		} `json:"created"`
		NotCreated map[string]struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		} `json:"notCreated"`
	}
	if err := json.Unmarshal(res[0].Args, &sr); err != nil {
		return "", err
	}
	if c, ok := sr.Created["e1"]; ok && c.ID != "" {
		return c.ID, nil
	}
	for _, nc := range sr.NotCreated {
		if nc.Description != "" {
			return "", fmt.Errorf("jmap create failed: %s", nc.Description)
		}
		return "", fmt.Errorf("jmap create failed: %s", nc.Type)
	}
	return "", errors.New("jmap create returned no id")
}

// SaveDraft stores an outgoing message in the Drafts mailbox.
func (j *JMAP) SaveDraft(ctx context.Context, out OutgoingEmail) (string, error) {
	boxes, err := j.Mailboxes(ctx)
	if err != nil {
		return "", err
	}
	drafts := findMailbox(boxes, "drafts")
	if drafts == "" {
		return "", errors.New("drafts mailbox not found")
	}
	out.SaveAsDraft = true
	obj, err := buildEmailObject(out, drafts, func(name, ctype string, data []byte) (string, error) {
		return j.UploadBlob(ctx, name, ctype, data)
	})
	if err != nil {
		return "", err
	}
	return j.createEmail(ctx, obj)
}

// UpdateDraft replaces the contents of an existing draft.
func (j *JMAP) UpdateDraft(ctx context.Context, id string, out OutgoingEmail) error {
	boxes, err := j.Mailboxes(ctx)
	if err != nil {
		return err
	}
	drafts := findMailbox(boxes, "drafts")
	if drafts == "" {
		return errors.New("drafts mailbox not found")
	}
	out.SaveAsDraft = true
	obj, err := buildEmailObject(out, drafts, func(name, ctype string, data []byte) (string, error) {
		return j.UploadBlob(ctx, name, ctype, data)
	})
	if err != nil {
		return err
	}
	delete(obj, "mailboxIds")
	return j.SetEmailUpdate(ctx, id, obj)
}

// SendEmail submits a message through EmailSubmission. When out.DraftID is set
// the existing draft is submitted, otherwise a transient draft is created.
func (j *JMAP) SendEmail(ctx context.Context, out OutgoingEmail) (string, error) {
	sess, err := j.Session(ctx)
	if err != nil {
		return "", err
	}
	acc := j.accountID(sess)
	boxes, err := j.Mailboxes(ctx)
	if err != nil {
		return "", err
	}
	drafts := findMailbox(boxes, "drafts")
	sent := findMailbox(boxes, "sent")

	identityID := out.IdentityID
	if identityID == "" {
		identities, err := j.Identities(ctx)
		if err != nil {
			return "", err
		}
		for _, id := range identities {
			if strings.EqualFold(id.Email, out.FromEmail) {
				identityID = id.ID
				if out.FromName == "" {
					out.FromName = id.Name
				}
				break
			}
		}
		if identityID == "" && len(identities) > 0 {
			identityID = identities[0].ID
		}
		if identityID == "" {
			return "", errors.New("no mail identity available")
		}
	}

	emailID := out.DraftID
	if emailID == "" {
		if drafts == "" {
			return "", errors.New("drafts mailbox not found")
		}
		obj, err := buildEmailObject(out, drafts, func(name, ctype string, data []byte) (string, error) {
			return j.UploadBlob(ctx, name, ctype, data)
		})
		if err != nil {
			return "", err
		}
		emailID, err = j.createEmail(ctx, obj)
		if err != nil {
			return "", err
		}
	}

	rcpts := make([]map[string]string, 0, len(out.To)+len(out.Cc)+len(out.Bcc))
	seen := map[string]bool{}
	for _, list := range [][]Address{out.To, out.Cc, out.Bcc} {
		for _, a := range list {
			email := strings.ToLower(strings.TrimSpace(a.Email))
			if email != "" && !seen[email] {
				seen[email] = true
				rcpts = append(rcpts, map[string]string{"email": email})
			}
		}
	}
	submission := map[string]any{
		"emailId":    emailID,
		"identityId": identityID,
		"envelope": map[string]any{
			"mailFrom": map[string]string{"email": out.FromEmail},
			"rcptTo":   rcpts,
		},
	}
	res, err := j.call(ctx, []string{capCore, capMail, capSubmission}, [][]any{
		{"EmailSubmission/set", map[string]any{"accountId": acc, "create": map[string]any{"s1": submission}}, "s0"},
	})
	if err != nil {
		return "", err
	}
	if len(res) == 0 {
		return "", errors.New("empty jmap response")
	}
	if err := responseError(res[0]); err != nil {
		return "", err
	}
	var sr struct {
		Created map[string]struct {
			ID string `json:"id"`
		} `json:"created"`
		NotCreated map[string]struct {
			Type        string `json:"type"`
			Description string `json:"description"`
		} `json:"notCreated"`
	}
	if err := json.Unmarshal(res[0].Args, &sr); err != nil {
		return "", err
	}
	if _, ok := sr.Created["s1"]; !ok {
		for _, nc := range sr.NotCreated {
			if nc.Description != "" {
				return "", fmt.Errorf("send failed: %s", nc.Description)
			}
			return "", fmt.Errorf("send failed: %s", nc.Type)
		}
		return "", errors.New("send failed")
	}
	if sent != "" {
		// Move the submitted message out of Drafts into Sent (best effort).
		_ = j.SetEmailUpdate(ctx, emailID, map[string]any{
			"mailboxIds":      map[string]bool{sent: true},
			"keywords/$draft": nil,
		})
	}
	return sr.Created["s1"].ID, nil
}

// ---- Bounce (DSN) processing for the notifications mailbox ------------------

var (
	dsnRecipientRe = regexp.MustCompile(`(?im)^Final-Recipient:\s*[^;]+;\s*([^\s<>]+)`)
	dsnStatusRe    = regexp.MustCompile(`(?im)^Status:\s*([0-9.]+)`)
	dsnActionRe    = regexp.MustCompile(`(?im)^Action:\s*(\w+)`)
	dsnDiagRe      = regexp.MustCompile(`(?im)^Diagnostic-Code:\s*(.+)$`)
	dsnOrigIDRe    = regexp.MustCompile(`(?im)^(?:Original-Message-ID|Message-ID):\s*(<[^>]+>)`)
)

func parseDSN(text string) []BounceReport {
	var out []BounceReport
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var block []string
	flush := func() {
		if len(block) == 0 {
			return
		}
		chunk := strings.Join(block, "\n")
		recip := dsnRecipientRe.FindStringSubmatch(chunk)
		if len(recip) == 2 && strings.Contains(recip[1], "@") {
			report := BounceReport{Recipient: strings.ToLower(strings.TrimSpace(recip[1]))}
			if m := dsnStatusRe.FindStringSubmatch(chunk); len(m) == 2 {
				report.Status = m[1]
			}
			if m := dsnActionRe.FindStringSubmatch(chunk); len(m) == 2 {
				report.Action = strings.ToLower(m[1])
			}
			if m := dsnDiagRe.FindStringSubmatch(chunk); len(m) == 2 {
				report.Diagnostic = strings.TrimSpace(m[1])
				if len(report.Diagnostic) > 200 {
					report.Diagnostic = report.Diagnostic[:200]
				}
			}
			if m := dsnOrigIDRe.FindStringSubmatch(chunk); len(m) == 2 {
				report.MessageID = strings.TrimSpace(m[1])
			}
			out = append(out, report)
		}
		block = nil
	}
	for _, line := range lines {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "final-recipient:") && len(block) > 0 {
			flush()
		}
		block = append(block, line)
	}
	flush()
	return out
}

// ListInboxBounces scans the notifications mailbox for unprocessed delivery
// status notifications and marks them processed.
func (j *JMAP) ListInboxBounces(ctx context.Context, limit int) ([]BounceReport, error) {
	if j == nil || j.SessionURL == "" || j.Password == "" {
		return nil, nil
	}
	sess, err := j.Session(ctx)
	if err != nil {
		return nil, err
	}
	acc := j.accountID(sess)
	boxes, err := j.Mailboxes(ctx)
	if err != nil {
		return nil, err
	}
	inbox := findMailbox(boxes, "inbox")
	if inbox == "" {
		return nil, nil
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	filter := map[string]any{"inMailbox": inbox, "text": "Final-Recipient", "notKeyword": "$bw-dsn-processed"}
	res, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Email/query", map[string]any{
			"accountId": acc, "filter": filter,
			"sort": []map[string]any{{"property": "receivedAt", "isAscending": false}}, "limit": limit,
		}, "q0"},
	})
	if err != nil {
		return nil, err
	}
	if len(res) == 0 {
		return nil, nil
	}
	if err := responseError(res[0]); err != nil {
		return nil, err
	}
	var qr struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(res[0].Args, &qr); err != nil || len(qr.IDs) == 0 {
		return nil, nil
	}
	getRes, err := j.call(ctx, []string{capCore, capMail}, [][]any{
		{"Email/get", map[string]any{
			"accountId": acc, "ids": qr.IDs,
			"properties":          []string{"id", "subject", "textBody", "bodyValues"},
			"fetchTextBodyValues": true, "maxBodyValueBytes": 200000,
		}, "g0"},
	})
	if err != nil {
		return nil, err
	}
	if len(getRes) == 0 {
		return nil, nil
	}
	if err := responseError(getRes[0]); err != nil {
		return nil, err
	}
	var gr struct {
		List []struct {
			ID       string `json:"id"`
			TextBody []struct {
				PartID string `json:"partId"`
			} `json:"textBody"`
			BodyValues map[string]struct {
				Value string `json:"value"`
			} `json:"bodyValues"`
		} `json:"list"`
	}
	if err := json.Unmarshal(getRes[0].Args, &gr); err != nil {
		return nil, err
	}
	var reports []BounceReport
	for _, e := range gr.List {
		var sb strings.Builder
		for _, part := range e.TextBody {
			if bv, ok := e.BodyValues[part.PartID]; ok {
				sb.WriteString(bv.Value)
				sb.WriteString("\n")
			}
		}
		reports = append(reports, parseDSN(sb.String())...)
		_ = j.SetEmailUpdate(ctx, e.ID, map[string]any{"keywords/$bw-dsn-processed": true, "keywords/$seen": true})
	}
	return reports, nil
}
