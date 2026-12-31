package privatekeys

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/json"
	"errors"
	"time"

	"ledgify/backend/internal/auth"
	"ledgify/backend/internal/ledger"

	"github.com/jackc/pgx/v5"
)

const maxCiphertext = 16384
const maxRecipients = 250

type Service struct{ Auth auth.Service }
type Backup struct {
	PublicKey       []byte `json:"publicKey"`
	EncryptedBackup []byte `json:"encryptedBackup"`
	BackupNonce     []byte `json:"backupNonce"`
	RecoverySalt    []byte `json:"recoverySalt"`
	Version         int64  `json:"version"`
}
type Recipient struct {
	UserID    string `json:"userId"`
	PublicKey []byte `json:"publicKey"`
}
type Recipients struct {
	PayerID string      `json:"payerId"`
	Readers []Recipient `json:"readers"`
	Missing int         `json:"missing"`
}
type WrappedKey struct {
	PublicKey  []byte `json:"publicKey"`
	SenderKey  []byte `json:"senderKey"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}
type Input struct {
	Version     int64                 `json:"version"`
	Ciphertext  []byte                `json:"ciphertext"`
	Nonce       []byte                `json:"nonce"`
	WrappedKeys map[string]WrappedKey `json:"wrappedKeys"`
}
type Record struct {
	Type       string     `json:"type"`
	ID         string     `json:"id"`
	PayerID    string     `json:"payerId"`
	Version    int64      `json:"version"`
	Ciphertext []byte     `json:"ciphertext"`
	Nonce      []byte     `json:"nonce"`
	WrappedKey WrappedKey `json:"wrappedKey"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}
type Candidate struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Cursor    string `json:"cursor"`
	CanRotate bool   `json:"canRotate"`
}

func (s Service) run(ctx context.Context, u auth.User, session, permission string, fn func(pgx.Tx) error) error {
	if e := ledger.Permit(u, permission); e != nil {
		return e
	}
	// The ledger transaction rechecks the current account and session under the
	// institution lock, also serializing key changes with membership changes.
	return (ledger.Service{Auth: s.Auth}).Operation(ctx, u, session, func(_ context.Context, tx pgx.Tx) error { return fn(tx) })
}
func validPublicKey(raw []byte) bool {
	if len(raw) != 32 {
		return false
	}
	curve := ecdh.X25519()
	p, e := curve.NewPublicKey(raw)
	if e != nil {
		return false
	}
	// An arbitrary fixed non-secret scalar is sufficient to reject low-order
	// public keys (ECDH rejects an all-zero shared secret).
	scalar := make([]byte, 32)
	scalar[0] = 1
	k, e := curve.NewPrivateKey(scalar)
	if e != nil {
		return false
	}
	_, e = k.ECDH(p)
	return e == nil
}
func scanBackup(row pgx.Row) (Backup, error) {
	var b Backup
	e := row.Scan(&b.PublicKey, &b.EncryptedBackup, &b.BackupNonce, &b.RecoverySalt, &b.Version)
	return b, ledger.Translate(e)
}
func (s Service) Backup(ctx context.Context, u auth.User, session string) (b Backup, e error) {
	e = s.run(ctx, u, session, "keys.self", func(tx pgx.Tx) error {
		var err error
		b, err = scanBackup(tx.QueryRow(ctx, `SELECT public_key,encrypted_backup,backup_nonce,recovery_salt,version FROM user_keys WHERE user_id=$1 AND deleted_at IS NULL`, u.ID))
		return err
	})
	return
}
func (s Service) SaveBackup(ctx context.Context, u auth.User, session string, in Backup) (b Backup, e error) {
	if !validPublicKey(in.PublicKey) || len(in.EncryptedBackup) != 48 || len(in.BackupNonce) != 24 || len(in.RecoverySalt) != 32 || in.Version < 0 {
		return b, ledger.Bad("Invalid key backup")
	}
	e = s.run(ctx, u, session, "keys.self", func(tx pgx.Tx) error {
		old, err := scanBackup(tx.QueryRow(ctx, `SELECT public_key,encrypted_backup,backup_nonce,recovery_salt,version FROM user_keys WHERE user_id=$1 AND deleted_at IS NULL FOR UPDATE`, u.ID))
		var domain *ledger.Error
		switch {
		case err == nil:
			if !bytes.Equal(old.PublicKey, in.PublicKey) {
				return ledger.Conflict("Existing identity keys cannot be replaced; recover your original key")
			}
			if old.Version != in.Version {
				return ledger.Conflict("Key backup changed; reload before saving")
			}
			b, err = scanBackup(tx.QueryRow(ctx, `UPDATE user_keys SET encrypted_backup=$2,backup_nonce=$3,recovery_salt=$4,version=version+1,updated_at=now() WHERE user_id=$1 RETURNING public_key,encrypted_backup,backup_nonce,recovery_salt,version`, u.ID, in.EncryptedBackup, in.BackupNonce, in.RecoverySalt))
		case errors.As(err, &domain) && domain.Status == 404:
			if in.Version != 0 {
				return ledger.Conflict("Key backup does not exist")
			}
			b, err = scanBackup(tx.QueryRow(ctx, `INSERT INTO user_keys(user_id,public_key,encrypted_backup,backup_nonce,recovery_salt) VALUES($1,$2,$3,$4,$5) RETURNING public_key,encrypted_backup,backup_nonce,recovery_salt,version`, u.ID, in.PublicKey, in.EncryptedBackup, in.BackupNonce, in.RecoverySalt))
		default:
			return err
		}
		if err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, u, "keys.backup_saved", u.ID)
	})
	return
}
func resolvePayer(ctx context.Context, tx pgx.Tx, u auth.User, kind, id string) (string, error) {
	if !ledger.ValidID(id) {
		return "", ledger.Bad("Invalid record ID")
	}
	var payer string
	var e error
	switch kind {
	case "payer_profile":
		e = tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id=$1 AND institution_id=$2 AND (role='payer' OR EXISTS(SELECT 1 FROM encrypted_records WHERE record_type='payer_profile' AND record_id=users.id AND deleted_at IS NULL)) AND ($3<>'payer' OR id=$4)`, id, u.InstitutionID, string(u.Role), u.ID).Scan(&payer)
	case "payment_note":
		e = tx.QueryRow(ctx, `SELECT p.payer_id::text FROM payments p JOIN users m ON m.id=p.payer_id WHERE p.id=$1 AND m.institution_id=$2 AND p.deleted_at IS NULL AND ($3<>'payer' OR p.payer_id=$4)`, id, u.InstitutionID, string(u.Role), u.ID).Scan(&payer)
	default:
		return "", ledger.Bad("Unknown private record type")
	}
	return payer, ledger.Translate(e)
}
func readers(ctx context.Context, tx pgx.Tx, u auth.User, payer string) (Recipients, error) {
	out := Recipients{PayerID: payer, Readers: []Recipient{}}
	rows, e := tx.Query(ctx, `SELECT m.id::text,k.public_key FROM users m LEFT JOIN user_keys k ON k.user_id=m.id AND k.deleted_at IS NULL WHERE m.institution_id=$1 AND m.status='active' AND m.deleted_at IS NULL AND (m.role IN ('admin','bursar') OR (m.role='payer' AND m.id=$2)) ORDER BY m.id`, u.InstitutionID, payer)
	if e != nil {
		return out, e
	}
	defer rows.Close()
	for rows.Next() {
		var r Recipient
		if e = rows.Scan(&r.UserID, &r.PublicKey); e != nil {
			return out, e
		}
		if len(r.PublicKey) == 0 {
			out.Missing++
			continue
		}
		if !validPublicKey(r.PublicKey) {
			return out, ledger.Conflict("A reader has an invalid identity key")
		}
		out.Readers = append(out.Readers, r)
	}
	if e = rows.Err(); e != nil {
		return out, e
	}
	if len(out.Readers) > maxRecipients {
		return out, ledger.Conflict("Too many encrypted-record recipients")
	}
	return out, nil
}
func (s Service) Recipients(ctx context.Context, u auth.User, session, kind, id string) (out Recipients, e error) {
	e = s.run(ctx, u, session, "keys.records", func(tx pgx.Tx) error {
		payer, err := resolvePayer(ctx, tx, u, kind, id)
		if err != nil {
			return err
		}
		out, err = readers(ctx, tx, u, payer)
		return err
	})
	return
}
func readRecord(ctx context.Context, tx pgx.Tx, u auth.User, kind, id, payer string) (Record, map[string]WrappedKey, error) {
	r := Record{Type: kind, ID: id, PayerID: payer}
	var raw []byte
	e := tx.QueryRow(ctx, `SELECT version,ciphertext,nonce,wrapped_keys,updated_at FROM encrypted_records WHERE institution_id=$1 AND record_type=$2 AND record_id=$3 AND payer_id=$4 AND deleted_at IS NULL`, u.InstitutionID, kind, id, payer).Scan(&r.Version, &r.Ciphertext, &r.Nonce, &raw, &r.UpdatedAt)
	if e != nil {
		return r, nil, ledger.Translate(e)
	}
	var wraps map[string]WrappedKey
	if e = json.Unmarshal(raw, &wraps); e != nil {
		return r, nil, e
	}
	return r, wraps, nil
}
func (s Service) Record(ctx context.Context, u auth.User, session, kind, id string) (out Record, e error) {
	e = s.run(ctx, u, session, "keys.records", func(tx pgx.Tx) error {
		payer, err := resolvePayer(ctx, tx, u, kind, id)
		if err != nil {
			return err
		}
		r, wraps, err := readRecord(ctx, tx, u, kind, id, payer)
		if err != nil {
			return err
		}
		wrap, ok := wraps[u.ID]
		if !ok {
			return &ledger.Error{Status: 409, Code: "key_not_shared", Message: "An existing reader must share this private record with your enrolled key"}
		}
		var pub []byte
		if err = tx.QueryRow(ctx, `SELECT public_key FROM user_keys WHERE user_id=$1 AND deleted_at IS NULL`, u.ID).Scan(&pub); err != nil {
			return ledger.Translate(err)
		}
		if !bytes.Equal(pub, wrap.PublicKey) {
			return ledger.Conflict("Private record key does not match your identity")
		}
		r.WrappedKey = wrap
		out = r
		return nil
	})
	return
}
func (s Service) SaveRecord(ctx context.Context, u auth.User, session, kind, id string, in Input) (out Record, e error) {
	if in.Version < 0 || len(in.Ciphertext) < 17 || len(in.Ciphertext) > maxCiphertext || len(in.Nonce) != 24 || len(in.WrappedKeys) == 0 || len(in.WrappedKeys) > maxRecipients {
		return out, ledger.Bad("Invalid encrypted record")
	}
	e = s.run(ctx, u, session, "keys.records", func(tx pgx.Tx) error {
		payer, err := resolvePayer(ctx, tx, u, kind, id)
		if err != nil {
			return err
		}
		rs, err := readers(ctx, tx, u, payer)
		if err != nil {
			return err
		}
		if len(in.WrappedKeys) != len(rs.Readers) {
			return ledger.Conflict("Recipient keys changed; reload and encrypt again")
		}
		for _, r := range rs.Readers {
			w, ok := in.WrappedKeys[r.UserID]
			if !ok || !bytes.Equal(w.PublicKey, r.PublicKey) || !validPublicKey(w.SenderKey) || len(w.Nonce) != 24 || len(w.Ciphertext) != 48 {
				return ledger.Conflict("Recipient keys changed or invalid key wrapping")
			}
		}
		own, ok := in.WrappedKeys[u.ID]
		if !ok {
			return ledger.Conflict("Set up your identity key before saving private records")
		}
		old, wraps, err := readRecord(ctx, tx, u, kind, id, payer)
		var domain *ledger.Error
		if err == nil {
			if _, ok = wraps[u.ID]; !ok {
				return ledger.Conflict("An existing reader must share this record before you can edit it")
			}
			if old.Version != in.Version {
				return ledger.Conflict("Private record changed; reload before saving")
			}
			if bytes.Equal(old.Nonce, in.Nonce) || bytes.Equal(old.Ciphertext, in.Ciphertext) {
				return ledger.Bad("Use a fresh record key and nonce for each update")
			}
			for uid, w := range in.WrappedKeys {
				if previous, exists := wraps[uid]; exists && bytes.Equal(previous.Ciphertext, w.Ciphertext) {
					return ledger.Bad("Wrap a fresh record key for every reader")
				}
			}
		} else if !errors.As(err, &domain) || domain.Status != 404 {
			return err
		} else if in.Version != 0 {
			return ledger.Conflict("Private record does not exist")
		}
		raw, err := json.Marshal(in.WrappedKeys)
		if err != nil {
			return err
		}
		out = Record{Type: kind, ID: id, PayerID: payer, Ciphertext: in.Ciphertext, Nonce: in.Nonce, WrappedKey: own}
		if in.Version == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO encrypted_records(institution_id,record_type,record_id,payer_id,ciphertext,nonce,wrapped_keys) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb) RETURNING version,updated_at`, u.InstitutionID, kind, id, payer, in.Ciphertext, in.Nonce, string(raw)).Scan(&out.Version, &out.UpdatedAt)
		} else {
			err = tx.QueryRow(ctx, `UPDATE encrypted_records SET ciphertext=$5,nonce=$6,wrapped_keys=$7::jsonb,version=version+1,updated_at=now() WHERE institution_id=$1 AND record_type=$2 AND record_id=$3 AND payer_id=$4 AND version=$8 AND deleted_at IS NULL RETURNING version,updated_at`, u.InstitutionID, kind, id, payer, in.Ciphertext, in.Nonce, string(raw), in.Version).Scan(&out.Version, &out.UpdatedAt)
		}
		if err != nil {
			return ledger.Translate(err)
		}
		return ledger.Audit(ctx, tx, u, "private_record.encrypted", id)
	})
	return
}
func (s Service) Pending(ctx context.Context, u auth.User, session, after string) (out []Candidate, e error) {
	out = []Candidate{}
	if after != "" && !ledger.ValidID(after) {
		return out, ledger.Bad("Invalid rotation cursor")
	}
	e = s.run(ctx, u, session, "keys.rotate", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT e.record_type,e.record_id::text,e.id::text,(e.wrapped_keys ? $2) FROM encrypted_records e WHERE e.institution_id=$1 AND e.deleted_at IS NULL AND ($3='' OR e.id>NULLIF($3,'')::uuid) AND (
   EXISTS(SELECT 1 FROM jsonb_object_keys(e.wrapped_keys) AS wrapped(uid) WHERE NOT EXISTS(SELECT 1 FROM users m JOIN user_keys k ON k.user_id=m.id AND k.deleted_at IS NULL WHERE m.id::text=wrapped.uid AND m.institution_id=e.institution_id AND m.status='active' AND m.deleted_at IS NULL AND (m.role IN ('admin','bursar') OR (m.role='payer' AND m.id=e.payer_id)) AND e.wrapped_keys->wrapped.uid->>'publicKey'=encode(k.public_key,'base64')))
   OR EXISTS(SELECT 1 FROM users m JOIN user_keys k ON k.user_id=m.id AND k.deleted_at IS NULL WHERE m.institution_id=e.institution_id AND m.status='active' AND m.deleted_at IS NULL AND (m.role IN ('admin','bursar') OR (m.role='payer' AND m.id=e.payer_id)) AND NOT (e.wrapped_keys ? m.id::text))
  ) ORDER BY e.id LIMIT 50`, u.InstitutionID, u.ID, after)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Candidate
			if err = rows.Scan(&c.Type, &c.ID, &c.Cursor, &c.CanRotate); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return
}
