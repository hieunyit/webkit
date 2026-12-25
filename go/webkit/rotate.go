package webkit

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
)

// RotateReport counts the rows of a `rotate-keys` run per key (label "<what>:v<version>"): Found = rows seen under that key, Rotated = rows
// re-encrypted under the current key (0 on --dry-run), Failed = rows no key in the keyring could open.
type RotateReport struct {
	Found, Rotated, Failed map[string]int
}

func newRotateReport() *RotateReport {
	return &RotateReport{Found: map[string]int{}, Rotated: map[string]int{}, Failed: map[string]int{}}
}

// FailedTotal is the number of rows no key in the keyring could open, across every label.
func (r *RotateReport) FailedTotal() int {
	n := 0
	for _, v := range r.Failed {
		n += v
	}
	return n
}

// HasFailures reports whether any row could not be decrypted: removing an old key from the keyring would then lose
// that data, so the CLI exits non-zero (CORE-08).
func (r *RotateReport) HasFailures() bool { return r.FailedTotal() > 0 }

func (r *RotateReport) Print(w io.Writer, dry bool) {
	labels := map[string]bool{}
	for _, m := range []map[string]int{r.Found, r.Rotated, r.Failed} {
		for k := range m {
			labels[k] = true
		}
	}
	ks := make([]string, 0, len(labels))
	for k := range labels {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	mode := "rotate-keys"
	if dry {
		mode += " (dry-run, nothing written)"
	}
	_, _ = fmt.Fprintln(w, mode)
	for _, k := range ks {
		_, _ = fmt.Fprintf(w, "  %-28s found=%d rotated=%d failed=%d\n", k, r.Found[k], r.Rotated[k], r.Failed[k])
	}
}

// rotateKeysInput carries the keyrings; Legacy (optional) is the pre-G7c keyring that sealed job payloads directly.
type rotateKeysInput struct {
	TOTP    *auth.Keyring
	JobSeal *keys.Keyring
	Legacy  *keys.Keyring
	DryRun  bool
	Batch   int
}

// rotateKeys re-encrypts, in keyset batches, everything stored under an older key version: TOTP secrets
// (core.mfa_factors.secret_enc) and sealed job payloads (core.jobs.payload.sealed). It is idempotent (rows already under
// the current key are only counted), safe to run beside a live app (every update is conditional on the old value, and
// the old key stays in the keyring until the operator removes it afterwards), and read-only with DryRun.
func rotateKeys(ctx context.Context, pool *pgxpool.Pool, in rotateKeysInput) (*RotateReport, error) {
	if in.Batch <= 0 {
		in.Batch = 500
	}
	rep := newRotateReport()
	if in.TOTP != nil {
		if err := rotateTOTP(ctx, pool, in, rep); err != nil {
			return rep, err
		}
	}
	if in.JobSeal != nil {
		if err := rotateJobs(ctx, pool, in, rep); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func rotateTOTP(ctx context.Context, pool *pgxpool.Pool, in rotateKeysInput, rep *RotateReport) error {
	last := uuid.Nil
	for {
		rows, err := pool.Query(ctx, `SELECT id, secret_enc, key_version FROM core.mfa_factors
			WHERE type = 'totp' AND secret_enc IS NOT NULL AND id > $1 ORDER BY id LIMIT $2`, last, in.Batch)
		if err != nil {
			return err
		}
		type row struct {
			id  uuid.UUID
			ct  []byte
			ver int
		}
		var batch []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.ct, &r.ver); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for _, r := range batch {
			last = r.id
			label := "totp:v" + strconv.Itoa(r.ver)
			rep.Found[label]++
			if r.ver == in.TOTP.Current() {
				continue
			}
			plain, err := in.TOTP.Open(r.ct, r.ver, r.id[:])
			if err != nil {
				rep.Failed[label]++
				continue
			}
			if in.DryRun {
				continue
			}
			ct, ver, err := in.TOTP.Seal(plain, r.id[:])
			if err != nil {
				return err
			}
			tag, err := pool.Exec(ctx, `UPDATE core.mfa_factors SET secret_enc = $2, key_version = $3 WHERE id = $1 AND key_version = $4 AND secret_enc = $5`,
				r.id, ct, ver, r.ver, r.ct)
			if err != nil {
				return err
			}
			rep.Rotated[label] += int(tag.RowsAffected())
		}
	}
}

func rotateJobs(ctx context.Context, pool *pgxpool.Pool, in rotateKeysInput, rep *RotateReport) error {
	last := uuid.Nil
	for {
		rows, err := pool.Query(ctx, `SELECT id, payload->>'sealed' FROM core.jobs
			WHERE payload ? 'sealed' AND id > $1 ORDER BY id LIMIT $2`, last, in.Batch)
		if err != nil {
			return err
		}
		type row struct {
			id     uuid.UUID
			sealed string
		}
		var batch []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.sealed); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for _, r := range batch {
			last = r.id
			ver, _, _ := strings.Cut(r.sealed, ".")
			label := "job_seal:v" + ver
			plain, err := in.JobSeal.Open(sealPurposeEmail, r.sealed)
			if err != nil && in.Legacy != nil {
				if p, e := in.Legacy.Open(sealPurposeEmail, r.sealed); e == nil {
					plain, err, label = p, nil, "job_seal:legacy_totp_v"+ver
				}
			}
			rep.Found[label]++
			if err != nil {
				rep.Failed[label]++
				continue
			}
			if label == "job_seal:v"+strconv.Itoa(in.JobSeal.Current()) {
				continue
			}
			if in.DryRun {
				continue
			}
			ns, err := in.JobSeal.Seal(sealPurposeEmail, plain)
			if err != nil {
				return err
			}
			tag, err := pool.Exec(ctx, `UPDATE core.jobs SET payload = jsonb_set(payload, '{sealed}', to_jsonb($2::text))
				WHERE id = $1 AND payload->>'sealed' = $3`, r.id, ns, r.sealed)
			if err != nil {
				return err
			}
			rep.Rotated[label] += int(tag.RowsAffected())
		}
	}
}

// rotateExitErr turns undecryptable rows into the command's error (CORE-08), so runbooks that gate key removal on
// the exit status stop; allowFailures keeps the old exit-0 behaviour. The report is printed before this is called.
func rotateExitErr(rep *RotateReport, allowFailures bool) error {
	if rep == nil || allowFailures || !rep.HasFailures() {
		return nil
	}
	return fmt.Errorf("rotate-keys: %d rows could not be decrypted (see report; --allow-failures to exit 0)", rep.FailedTotal())
}

// cliRotateKeys implements `rotate-keys [--dry-run] [--batch N] [--allow-failures]` (OPS-06). It exits non-zero when
// any row could not be decrypted, in dry-run too, unless --allow-failures is given.
func (a *App) cliRotateKeys(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("rotate-keys", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "count rows per key version without writing")
	batch := fs.Int("batch", 500, "rows per batch")
	allowFailures := fs.Bool("allow-failures", false, "exit 0 even when some rows could not be decrypted")
	if err := fs.Parse(args); err != nil {
		return err
	}
	totp, err := auth.ParseKeyring(os.Getenv("WEBKIT_KEYS_TOTP"))
	if err != nil {
		return errors.New("WEBKIT_KEYS_TOTP: " + err.Error())
	}
	jobKr, err := emailKeyring()
	if err != nil {
		return err
	}
	legacy, _ := keys.Parse(os.Getenv("WEBKIT_KEYS_TOTP"))
	if err := a.Start(ctx, false); err != nil {
		return err
	}
	defer a.Close()
	rep, err := rotateKeys(ctx, a.Pool(), rotateKeysInput{TOTP: totp, JobSeal: jobKr, Legacy: legacy, DryRun: *dry, Batch: *batch})
	if rep != nil {
		rep.Print(os.Stdout, *dry)
	}
	if err != nil {
		return err
	}
	return rotateExitErr(rep, *allowFailures)
}
