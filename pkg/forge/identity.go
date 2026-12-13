package forge

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

// CreatorIdentity holds the user's local Ed25519 signing keypair used to stamp
// verifiable creator provenance onto every forged species pack.
type CreatorIdentity struct {
	PrivateKey  ed25519.PrivateKey
	PublicKey   ed25519.PublicKey
	PubKeyB64   string
	PubKeyShort string
}

// openVerifiedDirFromRoot walks every ancestor component from the filesystem
// root down to dir via kernel-confined *os.Root handles, rejecting symlinks at
// ANY ancestor or target component (allowing only OS-verified macOS /tmp, /var,
// /etc -> private/* root aliases). Returns (nil, nil) if dir does not exist.
func openVerifiedDirFromRoot(dir string) (*os.Root, error) {
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return nil, fmt.Errorf("resolve directory path %s: %w", dir, err)
	}
	vol := filepath.VolumeName(abs)
	rootPath := vol + string(os.PathSeparator)
	rel := strings.TrimPrefix(abs, rootPath)
	var comps []string
	if rel != "" {
		for _, part := range strings.Split(rel, string(os.PathSeparator)) {
			if part == "" || part == "." {
				continue
			}
			comps = append(comps, part)
		}
	}
	if vol == "" && len(comps) > 0 && (comps[0] == "tmp" || comps[0] == "var" || comps[0] == "etc") {
		topPath := string(os.PathSeparator) + comps[0]
		if info, lerr := os.Lstat(topPath); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
			if target, rerr := os.Readlink(topPath); rerr == nil && filepath.Clean(target) == filepath.Join("private", comps[0]) {
				expanded := make([]string, 0, len(comps)+1)
				expanded = append(expanded, "private", comps[0])
				expanded = append(expanded, comps[1:]...)
				comps = expanded
			}
		}
	}

	cur, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, fmt.Errorf("open filesystem root %s: %w", rootPath, err)
	}
	for _, comp := range comps {
		if comp == "" || comp == "." || comp == ".." || strings.ContainsAny(comp, `/\`) {
			_ = cur.Close()
			return nil, fmt.Errorf("invalid path component %q", comp)
		}
		linfo, lerr := cur.Lstat(comp)
		if errors.Is(lerr, os.ErrNotExist) {
			_ = cur.Close()
			return nil, nil
		}
		if lerr != nil {
			_ = cur.Close()
			return nil, fmt.Errorf("stat path component %s: %w", filepath.Join(cur.Name(), comp), lerr)
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			full := filepath.Join(cur.Name(), comp)
			_ = cur.Close()
			return nil, fmt.Errorf("symlinks are forbidden in directory path: %s", full)
		}
		if !linfo.IsDir() {
			full := filepath.Join(cur.Name(), comp)
			_ = cur.Close()
			return nil, fmt.Errorf("path component is not a directory: %s", full)
		}
		next, oerr := cur.OpenRoot(comp)
		if oerr != nil {
			_ = cur.Close()
			return nil, fmt.Errorf("open directory %s: %w", filepath.Join(cur.Name(), comp), oerr)
		}
		ninfo, serr := next.Stat(".")
		if serr != nil || !ninfo.IsDir() || !os.SameFile(linfo, ninfo) {
			full := filepath.Join(cur.Name(), comp)
			_ = next.Close()
			_ = cur.Close()
			return nil, fmt.Errorf("directory identity changed during open: %s", full)
		}
		_ = cur.Close()
		cur = next
	}
	return cur, nil
}

func loadExistingIdentityFile(keyPath string) (*CreatorIdentity, error) {
	parentDir := filepath.Dir(keyPath)
	base := filepath.Base(keyPath)
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `/\`) {
		return nil, fmt.Errorf("invalid creator identity key filename: %s", keyPath)
	}
	parentRoot, err := openVerifiedDirFromRoot(parentDir)
	if err != nil {
		return nil, err
	}
	if parentRoot == nil {
		return nil, os.ErrNotExist
	}
	defer parentRoot.Close()

	info, err := parentRoot.Lstat(base)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing symlink creator identity key: %s", keyPath)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("creator identity key must be a regular file: %s", keyPath)
	}
	f, err := parentRoot.OpenFile(base, os.O_RDONLY|noFollowNonBlockFlags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(info, finfo) {
		return nil, fmt.Errorf("creator identity key identity changed during open: %s", keyPath)
	}
	data, err := io.ReadAll(io.LimitReader(f, 4096))
	if err != nil {
		return nil, err
	}
	seed, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if decErr != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("corrupt creator identity key at %s (preserving existing file; refuse to silently rotate)", keyPath)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	return identityFromPrivate(priv), nil
}

// EnsureCreatorIdentity loads an existing Ed25519 creator keypair from keyPath,
// or atomically and exclusively creates a new one (0600) ONLY when keyPath does
// not exist. Unreadable or corrupt existing key files are NEVER silently rotated
// or overwritten, and concurrent first-run creators safely converge on one key.
func EnsureCreatorIdentity(keyPath string) (*CreatorIdentity, error) {
	if strings.TrimSpace(keyPath) == "" {
		keyPath = DefaultIdentityKeyPath()
	}
	id, err := loadExistingIdentityFile(keyPath)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load creator identity key: %w", err)
	}

	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate Ed25519 creator key: %w", err)
	}
	dir := filepath.Dir(keyPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create creator key dir: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(priv.Seed()) + "\n"

	tmp, err := os.CreateTemp(dir, ".creator-key-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create temp creator key: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		cleanup()
		return nil, fmt.Errorf("chmod temp creator key: %w", err)
	}
	if _, err := tmp.Write([]byte(encoded)); err != nil {
		_ = tmp.Close()
		cleanup()
		return nil, fmt.Errorf("write temp creator key: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return nil, fmt.Errorf("close temp creator key: %w", err)
	}

	// Atomic exclusive commit: if a concurrent first-run process created keyPath
	// simultaneously, os.Link returns os.ErrExist and we reload the winner's key!
	if err := os.Link(tmpName, keyPath); err != nil {
		cleanup()
		if errors.Is(err, os.ErrExist) {
			return loadExistingIdentityFile(keyPath)
		}
		return nil, fmt.Errorf("commit creator key: %w", err)
	}
	_ = os.Remove(tmpName)
	return identityFromPrivate(priv), nil
}

func identityFromPrivate(priv ed25519.PrivateKey) *CreatorIdentity {
	pub := priv.Public().(ed25519.PublicKey)
	pubHash := sha256.Sum256(pub)
	return &CreatorIdentity{
		PrivateKey:  priv,
		PublicKey:   pub,
		PubKeyB64:   base64.StdEncoding.EncodeToString(pub),
		PubKeyShort: hex.EncodeToString(pubHash[:6]),
	}
}

// ComputeGenomeHash produces a canonical deterministic SHA-256 fingerprint over
// a species pack's identity, element, locomotion, palettes, and animation pixels.
// Creator signature fields are intentionally excluded so the hash stays invariant
// before and after signing.
func ComputeGenomeHash(t *sprite.Theme) (string, error) {
	if t == nil {
		return "", fmt.Errorf("theme is nil")
	}
	// Canonicalize through NormalizeTheme when valid so the hash is 100% invariant
	// across StampTheme, NormalizeTheme, marshalCompactPack, and JSON reload!
	if norm, err := sprite.NormalizeTheme(t); err == nil && norm != nil {
		t = norm
	}
	type canonicalFrame struct {
		Color  string   `json:"color,omitempty"`
		Pixels []string `json:"pixels,omitempty"`
		Lines  []string `json:"lines,omitempty"`
	}
	type canonicalAnim struct {
		FPS    int              `json:"fps"`
		Frames []canonicalFrame `json:"frames"`
	}
	canonStates := func(src map[sprite.BuddyState]sprite.StateAnimation) map[string]canonicalAnim {
		if len(src) == 0 {
			return nil
		}
		out := make(map[string]canonicalAnim, len(src))
		for st, anim := range src {
			frames := make([]canonicalFrame, 0, len(anim.Frames))
			for _, fr := range anim.Frames {
				cf := canonicalFrame{Color: fr.Color}
				if len(fr.Pixels) > 0 {
					cf.Pixels = fr.Pixels
				} else if len(fr.Lines) > 0 {
					cf.Lines = fr.Lines
				}
				frames = append(frames, cf)
			}
			out[string(st)] = canonicalAnim{FPS: anim.FPS, Frames: frames}
		}
		return out
	}

	type canonicalStage struct {
		Stage      int                      `json:"stage"`
		Name       string                   `json:"name"`
		Title      string                   `json:"title,omitempty"`
		MinLevel   int                      `json:"minLevel"`
		Locomotion string                   `json:"locomotion,omitempty"`
		Palette    map[string]string        `json:"palette,omitempty"`
		States     map[string]canonicalAnim `json:"states"`
	}
	type canonicalPayload struct {
		Name       string                   `json:"name"`
		Kind       string                   `json:"kind"`
		Element    string                   `json:"element,omitempty"`
		Locomotion string                   `json:"locomotion,omitempty"`
		Width      int                      `json:"width"`
		Height     int                      `json:"height"`
		Palette    map[string]string        `json:"palette,omitempty"`
		States     map[string]canonicalAnim `json:"states,omitempty"`
		Evolutions []canonicalStage         `json:"evolutions,omitempty"`
	}

	payload := canonicalPayload{
		Name:       strings.ToLower(strings.TrimSpace(t.Name)),
		Kind:       t.EffectiveKind(),
		Element:    strings.ToLower(strings.TrimSpace(t.Element)),
		Locomotion: strings.ToLower(strings.TrimSpace(t.Locomotion)),
		Width:      t.Width,
		Height:     t.Height,
		Palette:    t.Palette,
	}
	if len(t.Evolutions) > 0 {
		evs := make([]canonicalStage, 0, len(t.Evolutions))
		for _, ev := range t.Evolutions {
			evs = append(evs, canonicalStage{
				Stage:      ev.Stage,
				Name:       strings.TrimSpace(ev.Name),
				Title:      strings.TrimSpace(ev.Title),
				MinLevel:   ev.MinLevel,
				Locomotion: strings.ToLower(strings.TrimSpace(ev.Locomotion)),
				Palette:    ev.Palette,
				States:     canonStates(ev.States),
			})
		}
		sort.Slice(evs, func(i, j int) bool { return evs[i].Stage < evs[j].Stage })
		payload.Evolutions = evs
	} else {
		payload.States = canonStates(t.States)
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:16]), nil
}

func creatorSignaturePayload(genome, handle, tag string) []byte {
	return []byte("hexmoss:creator:v2\x00" + strings.TrimSpace(genome) + "\x00" + strings.TrimSpace(handle) + "\x00" + strings.TrimSpace(tag))
}

func legacyNyxoCreatorSignaturePayload(genome, handle, tag string) []byte {
	return []byte("nyxo:creator:v2\x00" + strings.TrimSpace(genome) + "\x00" + strings.TrimSpace(handle) + "\x00" + strings.TrimSpace(tag))
}

// StampTheme computes GenomeHash and stamps an Ed25519-signed Creator Tag onto t.
func StampTheme(t *sprite.Theme, id *CreatorIdentity, handle, tag, forgedWith string, now time.Time) error {
	if t == nil {
		return fmt.Errorf("theme is nil")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	genome, err := ComputeGenomeHash(t)
	if err != nil {
		return err
	}
	t.GenomeHash = genome

	cleanHandle := sanitizeCreatorHandle(handle)
	if cleanHandle == "" {
		cleanHandle = "@creator"
	}
	cleanTag := strings.TrimSpace(tag)
	meta := &sprite.CreatorMeta{
		Handle:     cleanHandle,
		Tag:        cleanTag,
		ForgedWith: strings.TrimSpace(forgedWith),
		CreatedAt:  now.UTC().Format(time.RFC3339),
	}
	if id != nil && len(id.PrivateKey) == ed25519.PrivateKeySize {
		sig := ed25519.Sign(id.PrivateKey, creatorSignaturePayload(genome, cleanHandle, cleanTag))
		meta.PubKeyShort = id.PubKeyShort
		meta.PubKey = id.PubKeyB64
		meta.Signature = base64.StdEncoding.EncodeToString(sig)
	}
	t.Creator = meta
	if strings.TrimSpace(t.Author) == "" {
		t.Author = cleanHandle
	}
	return nil
}

// VerifyThemeSignature checks that t's GenomeHash matches its pixel art and
// (when signed) cryptographically verifies the Ed25519 creator signature.
func VerifyThemeSignature(t *sprite.Theme) (verified bool, err error) {
	if t == nil {
		return false, fmt.Errorf("theme is nil")
	}
	expected, err := ComputeGenomeHash(t)
	if err != nil {
		return false, err
	}
	if t.GenomeHash == "" {
		return false, nil
	}
	if t.GenomeHash != expected {
		return false, fmt.Errorf("genome_hash mismatch: stored %s != computed %s", t.GenomeHash, expected)
	}
	if t.Creator == nil || t.Creator.PubKey == "" || t.Creator.Signature == "" {
		return false, nil
	}
	pubBytes, err := base64.StdEncoding.DecodeString(t.Creator.PubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return false, fmt.Errorf("invalid creator public key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(t.Creator.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return false, fmt.Errorf("invalid creator signature")
	}
	payload := creatorSignaturePayload(expected, t.Creator.Handle, t.Creator.Tag)
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), payload, sigBytes) {
		return false, fmt.Errorf("Ed25519 creator signature verification failed")
	}
	return true, nil
}

// VerifyLegacyNyxoThemeSignature checks whether t carries a valid pre-rebrand
// Ed25519 creator signature under the historical `nyxo:creator:v2` domain.
// Used exclusively to diagnose legacy migrated packs and allow the ORIGINAL
// author (holding the matching Ed25519 private key) to upgrade their own packs
// to `hexmoss:creator:v2` without ever altering third-party attribution.
func VerifyLegacyNyxoThemeSignature(t *sprite.Theme) (verified bool, err error) {
	if t == nil {
		return false, fmt.Errorf("theme is nil")
	}
	expected, err := ComputeGenomeHash(t)
	if err != nil {
		return false, err
	}
	if t.GenomeHash == "" || t.GenomeHash != expected {
		return false, nil
	}
	if t.Creator == nil || t.Creator.PubKey == "" || t.Creator.Signature == "" {
		return false, nil
	}
	pubBytes, err := base64.StdEncoding.DecodeString(t.Creator.PubKey)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return false, nil
	}
	sigBytes, err := base64.StdEncoding.DecodeString(t.Creator.Signature)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return false, nil
	}
	payload := legacyNyxoCreatorSignaturePayload(expected, t.Creator.Handle, t.Creator.Tag)
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), payload, sigBytes) {
		return false, nil
	}
	return true, nil
}

// ResignOwnedLegacyNyxoTheme upgrades a pack signed under `nyxo:creator:v2` to
// `hexmoss:creator:v2` ONLY when its existing Ed25519 signature is valid AND
// its embedded public key cryptographically matches id.PublicKey. Third-party
// packs are NEVER modified or re-attributed (returns resigned=false, nil).
func ResignOwnedLegacyNyxoTheme(t *sprite.Theme, id *CreatorIdentity) (resigned bool, err error) {
	if t == nil || id == nil || len(id.PrivateKey) != ed25519.PrivateKeySize || len(id.PublicKey) != ed25519.PublicKeySize {
		return false, nil
	}
	ok, verr := VerifyLegacyNyxoThemeSignature(t)
	if verr != nil || !ok {
		return false, verr
	}
	pubBytes, decErr := base64.StdEncoding.DecodeString(t.Creator.PubKey)
	if decErr != nil || len(pubBytes) != ed25519.PublicKeySize {
		return false, nil
	}
	if subtle.ConstantTimeCompare(pubBytes, id.PublicKey) != 1 {
		// Third-party pack: strictly preserve original creator attribution & signature.
		return false, nil
	}
	sig := ed25519.Sign(id.PrivateKey, creatorSignaturePayload(t.GenomeHash, t.Creator.Handle, t.Creator.Tag))
	t.Creator.Signature = base64.StdEncoding.EncodeToString(sig)
	t.Creator.PubKeyShort = id.PubKeyShort
	t.Creator.PubKey = id.PubKeyB64
	return true, nil
}

// LegacyPackUpgradeReport summarizes post-migration inspection of migrated
// custom species packs under ~/.config/hexmoss/packs.
type LegacyPackUpgradeReport struct {
	ResignedOwned    []string
	ThirdPartyLegacy []string
}

// acquirePackUpgradeLock acquires a kernel-managed advisory exclusive lock
// (flock LOCK_EX) on the persistent `.packs.lock` inode inside root. Unlike
// time-based stale lockfile deletion, the lock NEVER expires while held by a
// live process, is never unlinked (eliminating unlink-new-lock races), and is
// automatically released by the kernel if the holder exits or crashes.
//
// Uses explicit O_CREATE|O_EXCL -> O_RDWR fallback with bounded retry to avoid
// transient ENOENT races on concurrent first-time O_CREAT|O_NOFOLLOW openat()
// calls under macOS APFS.
func acquirePackUpgradeLock(root *os.Root) (func(), error) {
	const lockName = ".packs.lock"
	var (
		f       *os.File
		lastErr error
	)
	for attempt := 0; attempt < 16; attempt++ {
		cf, cerr := root.OpenFile(lockName, os.O_CREATE|os.O_EXCL|os.O_RDWR|noFollowFlag, 0600)
		if cerr == nil {
			f = cf
			break
		}
		if errors.Is(cerr, os.ErrExist) {
			of, oerr := root.OpenFile(lockName, os.O_RDWR|noFollowFlag, 0)
			if oerr == nil {
				f = of
				break
			}
			lastErr = oerr
			if errors.Is(oerr, os.ErrNotExist) {
				time.Sleep(5 * time.Millisecond)
				continue
			}
			return nil, fmt.Errorf("open existing pack dir lock %s/%s: %w", root.Name(), lockName, oerr)
		}
		lastErr = cerr
		if errors.Is(cerr, os.ErrNotExist) {
			time.Sleep(5 * time.Millisecond)
			continue
		}
		return nil, fmt.Errorf("create pack dir lock %s/%s: %w", root.Name(), lockName, cerr)
	}
	if f == nil {
		return nil, fmt.Errorf("open pack dir lock %s/%s after retries: %w", root.Name(), lockName, lastErr)
	}
	info, serr := f.Stat()
	if serr != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("pack dir lock %s/%s is not a regular file", root.Name(), lockName)
	}
	if err := lockFileExclusive(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("acquire flock on %s/%s: %w", root.Name(), lockName, err)
	}
	return func() {
		unlockFile(f)
		_ = f.Close()
	}, nil
}

// UpgradeMigratedLegacyPacks inspects regular `.json` packs inside packsDir
// (using an ancestor-verified symlink-safe *os.Root, serialized via an in-root
// lockfile, with O_NOFOLLOW|O_NONBLOCK + SameFile verification) after
// `hexmoss migrate-legacy`.
//   - Packs signed by the local user's own Ed25519 key under `nyxo:creator:v2`
//     are safely re-signed under `hexmoss:creator:v2` using compact JSON so
//     large valid packs stay within sprite.MaxThemeFileBytes (256 KiB).
//   - Packs signed by third-party creators under `nyxo:creator:v2` are left
//     untouched to preserve original author attribution and reported in
//     ThirdPartyLegacy.
func UpgradeMigratedLegacyPacks(packsDir, identityKeyPath string) (LegacyPackUpgradeReport, error) {
	var rep LegacyPackUpgradeReport
	if strings.TrimSpace(packsDir) == "" {
		return rep, nil
	}
	root, err := openVerifiedDirFromRoot(packsDir)
	if err != nil {
		return rep, err
	}
	if root == nil {
		return rep, nil
	}
	defer root.Close()

	unlock, lerr := acquirePackUpgradeLock(root)
	if lerr != nil {
		return rep, lerr
	}
	defer unlock()

	var ownerID *CreatorIdentity
	if strings.TrimSpace(identityKeyPath) != "" {
		if id, ierr := loadExistingIdentityFile(identityKeyPath); ierr == nil {
			ownerID = id
		} else if !errors.Is(ierr, os.ErrNotExist) {
			return rep, ierr
		}
	}

	dirFile, err := root.Open(".")
	if err != nil {
		return rep, err
	}
	entries, rerr := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if rerr != nil {
		return rep, rerr
	}

	const maxPackFileBytes = sprite.MaxThemeFileBytes
	for _, entry := range entries {
		name := entry.Name()
		if name == "" || strings.HasPrefix(name, ".") || !strings.HasSuffix(strings.ToLower(name), ".json") {
			continue
		}
		einfo, lerr := root.Lstat(name)
		if lerr != nil || einfo.Mode()&os.ModeSymlink != 0 || !einfo.Mode().IsRegular() || einfo.Size() > maxPackFileBytes {
			continue
		}
		f, oerr := root.OpenFile(name, os.O_RDONLY|noFollowNonBlockFlags, 0)
		if oerr != nil {
			if errors.Is(oerr, syscall.ELOOP) {
				continue
			}
			continue
		}
		finfo, serr := f.Stat()
		if serr != nil || !finfo.Mode().IsRegular() || !os.SameFile(einfo, finfo) || finfo.Size() > maxPackFileBytes {
			_ = f.Close()
			continue
		}
		raw, rdErr := io.ReadAll(io.LimitReader(f, maxPackFileBytes+1))
		_ = f.Close()
		if rdErr != nil || len(raw) > maxPackFileBytes {
			continue
		}
		var th sprite.Theme
		if jerr := json.Unmarshal(raw, &th); jerr != nil {
			continue
		}
		if ok, verr := VerifyThemeSignature(&th); verr == nil && ok {
			continue
		}
		legOK, _ := VerifyLegacyNyxoThemeSignature(&th)
		if !legOK {
			continue
		}
		if ownerID != nil {
			resigned, rserr := ResignOwnedLegacyNyxoTheme(&th, ownerID)
			if rserr != nil {
				return rep, rserr
			}
			if resigned {
				// Use compact JSON (never MarshalIndent) so large valid packs remain
				// well under sprite.MaxThemeFileBytes (256 KiB) after re-signing!
				out, merr := json.Marshal(&th)
				if merr != nil {
					return rep, merr
				}
				if len(out) > maxPackFileBytes {
					return rep, fmt.Errorf("re-signed pack %s exceeds loader limit (%d > %d bytes); original file preserved", name, len(out), maxPackFileBytes)
				}
				var rnd [8]byte
				if _, err := rand.Read(rnd[:]); err != nil {
					return rep, err
				}
				tmpName := ".resign-" + hex.EncodeToString(rnd[:]) + ".tmp"
				tf, terr := root.OpenFile(tmpName, os.O_RDWR|os.O_CREATE|os.O_EXCL|noFollowFlag, 0600)
				if terr != nil {
					return rep, terr
				}
				if cerr := tf.Chmod(0600); cerr != nil {
					_ = tf.Close()
					_ = root.Remove(tmpName)
					return rep, cerr
				}
				if _, werr := tf.Write(out); werr != nil {
					_ = tf.Close()
					_ = root.Remove(tmpName)
					return rep, werr
				}
				if cerr := tf.Close(); cerr != nil {
					_ = root.Remove(tmpName)
					return rep, cerr
				}
				// Re-verify target file identity right before rename to guard against swap.
				curInfo, clerr := root.Lstat(name)
				if clerr != nil || curInfo.Mode()&os.ModeSymlink != 0 || !os.SameFile(einfo, curInfo) {
					_ = root.Remove(tmpName)
					return rep, fmt.Errorf("pack %s changed concurrently before re-sign commit", name)
				}
				if rerr := root.Rename(tmpName, name); rerr != nil {
					_ = root.Remove(tmpName)
					return rep, rerr
				}
				rep.ResignedOwned = append(rep.ResignedOwned, name)
				continue
			}
		}
		author := ""
		if th.Creator != nil && th.Creator.Handle != "" {
			author = " (" + th.Creator.Handle + ")"
		}
		rep.ThirdPartyLegacy = append(rep.ThirdPartyLegacy, name+author)
	}
	return rep, nil
}

// ContrastReport summarizes palette legibility across dark and light terminals.
type ContrastReport struct {
	PaletteCount int
	MinLuma      uint8
	MaxLuma      uint8
	DarkOK       bool
	LightOK      bool
	Warnings     []string
}

// CheckContrast inspects t's compiled palette colors against dark and light backdrops.
func CheckContrast(t *sprite.Theme) ContrastReport {
	rep := ContrastReport{MinLuma: 255, MaxLuma: 0}
	if t == nil {
		return rep
	}
	pal := t.CompiledPalette()
	if len(pal) == 0 && len(t.Evolutions) > 0 {
		pal = t.Evolutions[0].CompiledPalette()
	}
	for _, rgb := range pal {
		if rgb.Transparent {
			continue
		}
		rep.PaletteCount++
		l := rgb.Luminance()
		if l < rep.MinLuma {
			rep.MinLuma = l
		}
		if l > rep.MaxLuma {
			rep.MaxLuma = l
		}
	}
	if rep.PaletteCount == 0 {
		rep.MinLuma = 0
		rep.Warnings = append(rep.Warnings, "no visible opaque colors found in palette")
		return rep
	}
	rep.DarkOK = rep.MaxLuma >= 85
	rep.LightOK = rep.MinLuma <= 185
	if !rep.DarkOK {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("low brightness on dark terminals (max luma %d < 85)", rep.MaxLuma))
	}
	if !rep.LightOK {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("low contrast on light terminals (min luma %d > 185)", rep.MinLuma))
	}
	return rep
}
