package auth

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

const (
	enrollPrefix  = "wken_"
	machinePrefix = "wkmt_"
	enrollPath    = "/auth/machine-enrollments"
	renewPath     = "/auth/machine-renewals"
)

type machineCA struct {
	cert *x509.Certificate
	key  crypto.Signer
}

// LoadMachineCA runs once before serving. Only a dedicated client CA signs
// machine certificates. The HTTPS server key has a separate configuration.
func (s *Service) LoadMachineCA(cert, key string) error {
	if cert == "" && key == "" {
		return nil
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return err
	}
	ca, err := x509.ParseCertificate(pair.Certificate[0])
	signer, ok := pair.PrivateKey.(crypto.Signer)
	if err != nil || !ok || !ca.IsCA || ca.KeyUsage&x509.KeyUsageCertSign == 0 || ca.NotBefore.After(s.now()) || !s.now().Before(ca.NotAfter) {
		return errors.New("invalid machine signing CA")
	}
	s.machineCA = &machineCA{ca, signer}
	return nil
}

func (s *Service) machineLeaf(r *http.Request) []byte {
	if s.machineCA == nil || r.TLS == nil || !r.TLS.HandshakeComplete || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
		return nil
	}
	leaf := r.TLS.PeerCertificates[0]
	if leaf.IsCA || leaf.NotBefore.After(s.now()) || !s.now().Before(leaf.NotAfter) || !s.now().Before(s.machineCA.cert.NotAfter) ||
		leaf.CheckSignatureFrom(s.machineCA.cert) != nil {
		return nil
	}
	return sha(leaf.Raw)
}

// Both entry checks and rotations require current approval, the registered SA
// and active owner, plus a live runner permission on exactly this scope.
const machineBindingSQL = `
 FROM core.machine_credentials c
 JOIN core.plugins pl ON pl.id=c.plugin_id AND pl.enabled AND pl.state='active' AND pl.approved_capabilities->'machine_tx'='true'::jsonb
 JOIN core.plugin_grants gr ON gr.plugin_id=c.plugin_id AND gr.machine_tx
 JOIN core.service_accounts sa ON sa.id=c.service_account_id AND sa.status='active' AND sa.owner_user_id=c.owner_user_id
 JOIN core.users u ON u.id=c.owner_user_id AND u.status='active'
 JOIN core.role_bindings rb ON rb.subject_type='service_account' AND rb.subject_id=sa.id AND rb.scope_module=c.plugin_id
 AND rb.scope_kind=c.scope_kind AND rb.scope_id=c.scope_id AND (rb.expires_at IS NULL OR rb.expires_at>clock_timestamp())
 JOIN core.role_permissions rp ON rp.role_id=rb.role_id AND rp.permission_code=c.plugin_id||':runner'
 JOIN core.permissions pm ON pm.code=rp.permission_code AND pm.module=c.plugin_id AND NOT pm.is_global_only
 WHERE c.token_hash=$1 AND c.certificate_hash IS NOT DISTINCT FROM $2::bytea
 AND c.revoked_at IS NULL AND c.expires_at>clock_timestamp()`

// machineAuthSQL is the per-request form of machineBindingSQL: the same conditions, but each group of tables is an
// EXISTS subquery fenced by OFFSET 0 (not pulled up into the parent). With the 8-table join the planner explored every
// join order (80-140 ms of planning per request under load); here it plans one keyed lookup plus three small ones.
// The exchange (rotation) query keeps machineBindingSQL because it also locks those rows and reads rb.expires_at.
// TestMachineAuthSQLMatchesBinding keeps the two in step.
const machineAuthSQL = `
 FROM core.machine_credentials c
 WHERE c.token_hash=$1 AND c.certificate_hash IS NOT DISTINCT FROM $2::bytea
 AND c.revoked_at IS NULL AND c.expires_at>clock_timestamp()
 AND EXISTS (SELECT 1 FROM core.plugins pl JOIN core.plugin_grants gr ON gr.plugin_id=pl.id AND gr.machine_tx
   WHERE pl.id=c.plugin_id AND pl.enabled AND pl.state='active' AND pl.approved_capabilities->'machine_tx'='true'::jsonb OFFSET 0)
 AND EXISTS (SELECT 1 FROM core.service_accounts sa JOIN core.users u ON u.id=sa.owner_user_id AND u.status='active'
   WHERE sa.id=c.service_account_id AND sa.owner_user_id=c.owner_user_id AND sa.status='active' OFFSET 0)
 AND EXISTS (SELECT 1 FROM core.role_bindings rb
   JOIN core.role_permissions rp ON rp.role_id=rb.role_id AND rp.permission_code=c.plugin_id||':runner'
   JOIN core.permissions pm ON pm.code=rp.permission_code AND pm.module=c.plugin_id AND NOT pm.is_global_only
   WHERE rb.subject_type='service_account' AND rb.subject_id=c.service_account_id AND rb.scope_module=c.plugin_id
   AND rb.scope_kind=c.scope_kind AND rb.scope_id=c.scope_id AND (rb.expires_at IS NULL OR rb.expires_at>clock_timestamp()) OFFSET 0)`

// machineTicketSQL authenticates a runner request (machineAuthSQL) and, in the same statement, writes its request
// ticket: a machine proof with no transaction id, consumed by core_api.machine_require in the plugin transaction the
// host opens for the request (RequireInTx, migration 202612291000). One statement and one transaction (an UNLOGGED row:
// no WAL but the commit record, no flush wait) instead of a read here and a proof INSERT once the plugin transaction
// exists. No row: no credential, no ticket.
const machineTicketSQL = `WITH c AS MATERIALIZED (SELECT c.plugin_id,c.runner_id,c.service_account_id,c.scope_kind,c.scope_id,c.env,c.protocol,c.generation` +
	machineAuthSQL + `),
 t AS (INSERT INTO core.machine_tx_proofs (id,plugin_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,expires_at)
   SELECT $3,plugin_id,'require',runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,clock_timestamp()+interval '15 seconds' FROM c)
 SELECT plugin_id,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation FROM c`

func (s *Service) authenticateMachine(r *http.Request, raw string) (machineRequest, error) {
	var m machineRequest
	leaf := s.machineLeaf(r)
	if s.DB == nil || leaf == nil || r.Method != http.MethodPost || len(raw) != len(machinePrefix)+43 || len(r.Header.Values("Authorization")) != 1 {
		return m, module.ErrPermissionDenied
	}
	t := &machineTicket{id: uuid.New(), at: time.Now()}
	err := s.DB.QueryRow(r.Context(), machineTicketSQL, sha([]byte(raw)), leaf, t.id).Scan(
		&m.Scope.Module, &m.RunnerID, &m.ServiceAccountID, &m.Scope.Kind, &m.Scope.ID, &m.Env, &m.Protocol, &m.Generation)
	if err == nil {
		m.ticket = t
	}
	return m, err
}

type machineExchange struct {
	PluginID string    `json:"plugin_id"`
	RunnerID uuid.UUID `json:"runner_id"`
	CSR      string    `json:"csr_pem"`
}

// machineResponse is the reply of both exchange routes (MachineCredential in api/core.openapi.yaml). Its members are
// frozen: runners decode it with DisallowUnknownFields, and a runner that cannot read the reply can neither enroll
// nor renew. Add a member only behind a version or capability the request sends, and only in replies to requests
// that send it. TestMachineCredentialReplyFrozen holds the list.
type machineResponse struct {
	Certificate string    `json:"certificate_pem"`
	Token       string    `json:"token"`
	ExpiresAt   time.Time `json:"expires_at"`
	Generation  int64     `json:"generation"`
	ScopeID     uuid.UUID `json:"scope_id"`
	Env         string    `json:"env"`
}

// ExchangeMachine handles the two registered direct-TLS credential exchange routes.
func (s *Service) ExchangeMachine(w http.ResponseWriter, r *http.Request) {
	path := apiPath(r)
	renew := path == renewPath
	_, cookieErr := r.Cookie(s.Cfg.CookieName)
	w.Header().Set("Cache-Control", "no-store")
	deny := func(reason string) {
		s.Log.Warn("machine exchange denied", "path", path, "reason", reason, "ip", s.Meta(r).IP)
		apierr.Write(w, r, apierr.Unauthenticated())
	}
	if s.machineCA == nil || s.DB == nil || s.Audit == nil || r.Method != http.MethodPost || (!renew && path != enrollPath) || cookieErr == nil || r.TLS == nil || !r.TLS.HandshakeComplete ||
		len(r.Header.Values("Authorization")) != 1 {
		deny("request")
		return
	}
	var leaf []byte
	prefix := enrollPrefix
	if renew {
		leaf = s.machineLeaf(r)
		if leaf == nil {
			deny("client_certificate")
			return
		}
		prefix = machinePrefix
	}
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || !strings.HasPrefix(token, prefix) || len(token) != len(prefix)+43 {
		deny("authorization")
		return
	}
	var in machineExchange
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(&struct{}{}) != io.EOF || in.PluginID == "" || in.RunnerID == uuid.Nil {
		deny("body")
		return
	}
	block, rest := pem.Decode([]byte(in.CSR))
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(bytes.TrimSpace(rest)) != 0 {
		deny("csr_format")
		return
	}
	csr, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		deny("csr_parse")
		return
	}
	pub, ok := csr.PublicKey.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() || len(csr.Extensions) > 0 || csr.CheckSignature() != nil ||
		(csr.Subject.CommonName != "" && csr.Subject.CommonName != in.RunnerID.String()) {
		deny("csr_key")
		return
	}

	ctx := r.Context()
	var out machineResponse
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var sa uuid.UUID
		var kind string
		var until time.Time
		err := tx.QueryRow(ctx, `SELECT c.service_account_id,c.scope_kind,c.scope_id,c.env,c.generation,least(c.expires_at,rb.expires_at)`+machineBindingSQL+
			` AND c.plugin_id=$3 AND c.runner_id=$4 AND (NOT $5 OR c.expires_at <= clock_timestamp()+interval '12 hours') FOR UPDATE OF c FOR SHARE OF pl,sa,u,rb,rp,pm`,
			sha([]byte(token)), leaf, in.PluginID, in.RunnerID, renew).Scan(&sa, &kind, &out.ScopeID, &out.Env, &out.Generation, &until)
		if err != nil {
			return err
		}
		if renew {
			if err := tx.QueryRow(ctx, `SELECT nextval('core.machine_generation')`).Scan(&out.Generation); err != nil {
				return err
			}
		}
		now := s.now()
		out.ExpiresAt = now.Add(24 * time.Hour).UTC().Truncate(time.Second)
		if !now.Before(until) || out.ExpiresAt.After(s.machineCA.cert.NotAfter) {
			return module.ErrPermissionDenied
		}
		cert := &x509.Certificate{SerialNumber: new(big.Int).SetBytes(randBytes(16)), Subject: pkix.Name{CommonName: in.RunnerID.String()},
			NotBefore: now.Add(-time.Minute), NotAfter: out.ExpiresAt, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, BasicConstraintsValid: true}
		der, err := x509.CreateCertificate(rand.Reader, cert, s.machineCA.cert, pub, s.machineCA.key)
		if err != nil {
			return err
		}
		out.Certificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
		out.Token = machinePrefix + randToken(32)
		meta := s.Meta(r)
		actx := actorctx.With(ctx, module.Actor{SubjectType: OwnerServiceAccount, ID: sa, IP: meta.IP, RequestID: meta.RequestID})
		if err := s.Audit.InTx(actx, tx, module.AuditEntry{Action: "auth.machine_issued", TargetType: "runner", TargetID: in.RunnerID,
			Scope: &module.ScopeRef{Module: in.PluginID, Kind: kind, ID: out.ScopeID}}); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE core.machine_credentials SET token_hash=$1,certificate_hash=$2,generation=$3,expires_at=$4
 WHERE plugin_id=$5 AND runner_id=$6 AND $7::timestamptz>clock_timestamp()`, sha([]byte(out.Token)), sha(der), out.Generation, out.ExpiresAt, in.PluginID, in.RunnerID, until)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return module.ErrPermissionDenied
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, module.ErrPermissionDenied) {
		deny("binding")
		return
	}
	if err != nil {
		apierr.Write(w, r, apierr.New("unavailable"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
