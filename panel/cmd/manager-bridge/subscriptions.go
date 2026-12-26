package main

import (
 "naiveproxy-panel/internal/clientconfig"
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
 "sync"
	"time"
)

var subscriptionMutex sync.Mutex

type subscriptionTokenDocument struct {
	Version int               `json:"version"`
	Tokens  map[string]string `json:"tokens"`
}

func subscriptionPolicyAllows(policy accountPolicy) bool {
	if policy.Disabled {
		return false
	}
	if policy.ExpiresAt == "" {
		return true
	}
	expiresAt, err := time.Parse(time.RFC3339, policy.ExpiresAt)
	return err == nil && time.Now().Before(expiresAt)
}

func (b bridge) readSubscriptionTokens() (subscriptionTokenDocument, error) {
	doc := subscriptionTokenDocument{Version: 1, Tokens: map[string]string{}}
	if b.subscriptionFile == "" {
		return doc, errors.New("subscription storage is not configured")
	}
	info, err := os.Lstat(b.subscriptionFile)
	if errors.Is(err, os.ErrNotExist) {
		return doc, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0600 {
		return doc, errors.New("subscription storage is unsafe")
	}
	fd, err := syscall.Open(b.subscriptionFile, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return doc, err
	}
	file := os.NewFile(uintptr(fd), b.subscriptionFile)
	if file == nil {
		_ = syscall.Close(fd)
		return doc, errors.New("subscription storage could not be opened")
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return doc, err
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || (os.Geteuid() == 0 && stat.Uid != 0) || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
		return doc, errors.New("subscription storage ownership or permissions are unsafe")
	}
	decoder := json.NewDecoder(io.LimitReader(file, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return doc, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return doc, errors.New("subscription storage has trailing data")
	}
	if doc.Version != 1 || doc.Tokens == nil || len(doc.Tokens) > 500 {
		return doc, errors.New("subscription storage has an invalid schema")
	}
	for username, token := range doc.Tokens {
		if !usernamePattern.MatchString(username) || len(token) != 43 {
			return doc, errors.New("subscription storage contains an invalid entry")
		}
		if _, err := base64.RawURLEncoding.DecodeString(token); err != nil {
			return doc, errors.New("subscription storage contains an invalid token")
		}
	}
	return doc, nil
}

func (b bridge) writeSubscriptionTokens(doc subscriptionTokenDocument) error {
	if b.subscriptionFile == "" {
		return errors.New("subscription storage is not configured")
	}
	dir := filepath.Dir(b.subscriptionFile)
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return errors.New("subscription storage directory is unsafe")
	}
	tmp, err := os.CreateTemp(dir, ".subscriptions-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if os.Geteuid() == 0 {
		if err := tmp.Chown(0, 0); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := json.NewEncoder(tmp).Encode(doc); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, b.subscriptionFile); err != nil {
		return err
	}
	dirFD, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer dirFD.Close()
	return dirFD.Sync()
}

func (b bridge) invalidateSubscription(username string) {
	if !usernamePattern.MatchString(username) || b.subscriptionFile == "" {
		return
	}
	doc, err := b.readSubscriptionTokens()
	if err != nil {
		return
	}
	if _, ok := doc.Tokens[username]; !ok {
		return
	}
	delete(doc.Tokens, username)
	_ = b.writeSubscriptionTokens(doc)
}

func (b bridge) subscriptionForUser(req request) response {
	var payload struct {
		Username string `json:"username"`
	}
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || !usernamePattern.MatchString(payload.Username) {
		return response{Error: "invalid subscription request"}
	}
	snapshot, err := b.readSnapshot()
	if err != nil {
		return response{Error: "user metadata is unavailable"}
	}
	found := false
	for _, username := range snapshot.Usernames {
		if username == payload.Username {
			found = true
			break
		}
	}
	if !found {
		return response{Error: "user is unavailable"}
	}
	policy, _, err := b.readUserPolicy(payload.Username)
	if err != nil || !subscriptionPolicyAllows(policy) {
		return response{Error: "user is disabled or unavailable"}
	}
	doc, err := b.readSubscriptionTokens()
	if err != nil {
		return response{Error: "subscription storage is unavailable"}
	}
	token := doc.Tokens[payload.Username]
	if token == "" || req.Operation=="users.subscription.rotate" {
		secret := make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return response{Error: "subscription token could not be generated"}
		}
		token = base64.RawURLEncoding.EncodeToString(secret)
		doc.Tokens[payload.Username] = token
		if err := b.writeSubscriptionTokens(doc); err != nil {
			return response{Error: "subscription token could not be saved"}
		}
	}
	return response{OK: true, Data: map[string]string{"token": token}}
}

func (b bridge) subscriptionContent(req request) response {
	var payload struct {
		Token string `json:"token"`
		Format string `json:"format,omitempty"`
	}
	decoder := json.NewDecoder(bytes.NewReader(req.Payload))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || len(payload.Token) != 43 || (payload.Format != "" && payload.Format != "uri" && payload.Format != "sing-box" && payload.Format != "sing-box-1.14") {
		return response{Error: "invalid subscription token"}
	}
	if _, err := base64.RawURLEncoding.DecodeString(payload.Token); err != nil {
		return response{Error: "invalid subscription token"}
	}
	doc, err := b.readSubscriptionTokens()
	if err != nil {
		return response{Error: "subscription is unavailable"}
	}
	username := ""
	for candidate, token := range doc.Tokens {
		if subtle.ConstantTimeCompare([]byte(token), []byte(payload.Token)) == 1 {
			username = candidate
		}
	}
	if username == "" {
		return response{Error: "subscription is unavailable"}
	}
	snapshot, err := b.readSnapshot()
	if err != nil {
		return response{Error: "subscription is unavailable"}
	}
	found := false
	for _, candidate := range snapshot.Usernames {
		if candidate == username {
			found = true
			break
		}
	}
	if !found {
		return response{Error: "subscription is unavailable"}
	}
	policy, _, err := b.readUserPolicy(username)
	if err != nil || !subscriptionPolicyAllows(policy) {
		return response{Error: "subscription is unavailable"}
	}
	result := b.userClientBundle(request{Operation: "users.clients", Payload: json.RawMessage(`{"username":` + quoteJSON(username) + `}`)})
	if !result.OK {
		return response{Error: "subscription is temporarily unavailable"}
	}
	raw, err := json.Marshal(result.Data)
	if err != nil {
		return response{Error: "subscription is temporarily unavailable"}
	}
	var bundle userClientBundle
	if err := json.Unmarshal(raw, &bundle); err != nil || bundle.NaiveLink == "" || bundle.ShadowrocketLink == "" {
		return response{Error: "subscription is temporarily unavailable"}
	}
	if payload.Format == "sing-box" || payload.Format == "sing-box-1.14" {
		policy, err := b.readClientRouting()
		if err != nil { return response{Error: "routing settings unavailable"} }
		policy, err = b.userEgressDNS(policy,username)
		if err != nil { return response{Error:"egress settings unavailable"} }
		content, err := compileSubscription(bundle.NaiveLink, policy, snapshot.Server.UOT,snapshot.Server.TFO,snapshot.Server.Client)
		if err != nil {
			return response{Error: "subscription is temporarily unavailable"}
		}
		return response{OK: true, Data: map[string]string{"content": content}}
	}
	return response{OK: true, Data: map[string]string{"content": bundle.NaiveLink + "\n" + bundle.ShadowrocketLink + "\n"}}
}

func singBoxSubscription(rawLink string) (string, error) {
	return singBoxSubscriptionWithRouting(rawLink, defaultClientRouting())
}

func singBoxSubscriptionWithRouting(rawLink string, routing clientRouting) (string, error) {
	return compileSubscription(rawLink,routing,false,nil,nil)
}

func compileSubscription(rawLink string,routing clientRouting,uot bool,tfo *bool,client *clientconfig.Options)(string,error){
 if err:=routing.validateDNS();err!=nil{return "",err}
	profile, err := clientconfig.Parse(rawLink)
	if err != nil { return "", err }
	profile.UOT,profile.TFO,profile.Options=uot,tfo,client
 return profile.SingBox(routing.DirectDNS, routing.ProxyDNS, routing.proxyDNSTLSName(), func(config map[string]any) {
		applyClientRouting(config, routing,uot)
	})
}

func quoteJSON(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
