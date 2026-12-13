package trade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1vk3y/hexmoss/pkg/adapter"
	"github.com/1vk3y/hexmoss/pkg/forge"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

func TestCommitRevealSignedTradeRoundTripAndAntiReplay(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	regAlice := sprite.NewRegistry()
	regBob := sprite.NewRegistry()

	idAlice, err := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	if err != nil {
		t.Fatalf("alice identity: %v", err)
	}
	idBob, err := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))
	if err != nil {
		t.Fatalf("bob identity: %v", err)
	}

	profAlice := growth.NewProfile()
	profAlice.ActiveSpecies = "astra"
	spA := profAlice.EnsureSpecies("astra")
	spA.Level = 8
	spA.Nickname = "StarFox"
	spA.AdoptedAt = now

	profBob := growth.NewProfile()
	profBob.ActiveSpecies = "pyro"
	spB := profBob.EnsureSpecies("pyro")
	spB.Level = 9
	spB.Nickname = "EmberWing"
	spB.Personality = "feisty"
	spB.AdoptedAt = now

	aliceTrades := filepath.Join(tmp, "trades-alice")
	bobTrades := filepath.Join(tmp, "trades-bob")
	alicePacks := filepath.Join(tmp, "packs-alice")
	bobPacks := filepath.Join(tmp, "packs-bob")

	astra, _ := regAlice.Get("astra")
	pyro, _ := regBob.Get("pyro")

	// Step 1: Alice creates signed offer code HMO1
	offerCode, offerSess, err := CreateOffer(profAlice, "astra", astra, idAlice, "@alice", aliceTrades, now)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	if !strings.HasPrefix(offerCode, PrefixOffer) {
		t.Fatalf("offer code missing prefix %s", PrefixOffer)
	}
	kind, summary, err := InspectCode(offerCode, now)
	if err != nil || kind != "offer" || !strings.Contains(summary, "@alice") {
		t.Fatalf("InspectCode(offer): kind=%q summary=%q err=%v", kind, summary, err)
	}

	// Step 2: Bob verifies offer (even with whitespace/linebreaks!) & creates HMA1
	wrappedOffer := offerCode[:20] + "\n  " + offerCode[20:]
	acceptCode, parsedOffer, _, err := AcceptOffer(wrappedOffer, profBob, "pyro", pyro, idBob, "@bob", bobTrades, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("AcceptOffer: %v", err)
	}
	if parsedOffer.TradeID != offerSess.TradeID {
		t.Fatalf("parsed trade_id %q != %q", parsedOffer.TradeID, offerSess.TradeID)
	}

	// Step 3: Alice completes trade & outputs HMF1 finalize code
	finCode, resAlice, err := CompleteTrade(acceptCode, profAlice, regAlice, alicePacks, idAlice, aliceTrades, now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("CompleteTrade: %v", err)
	}
	if resAlice.ReceivedSpecies != "pyro" || resAlice.OriginalTrainer != "@bob" || profAlice.TotalTrades != 1 {
		t.Fatalf("unexpected Alice trade result: %+v (totalTrades=%d)", resAlice, profAlice.TotalTrades)
	}
	if !resAlice.Mutation.CrossElementBonus || resAlice.Mutation.ThresholdPermille != BaseChromaPermille+CrossElementBonusPermille {
		t.Fatalf("expected cross-element bonus (astra cosmic vs pyro flame), got %+v", resAlice.Mutation)
	}
	if _, ok := profAlice.Achievements["first_trade"]; !ok {
		t.Fatalf("expected first_trade achievement unlocked for Alice")
	}

	// Idempotent confirmation resend: re-submitting Bob's exact verified HMA1 returns
	// the original HMF1 finalize code WITHOUT mutating Alice's profile!
	finResend, _, err := CompleteTrade(acceptCode, profAlice, regAlice, alicePacks, idAlice, aliceTrades, now.Add(3*time.Minute))
	if err != nil || finResend != finCode {
		t.Fatalf("expected idempotent finalize resend for exact same acceptCode: fin=%q err=%v", finResend, err)
	}
	if profAlice.TotalTrades != 1 {
		t.Fatalf("idempotent finalize resend must not increment TotalTrades (got %d)", profAlice.TotalTrades)
	}
	// Anti-replay: a DIFFERENT acceptCode for the same trade MUST be rejected!
	idCarol, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "carol.key"))
	profCarol := growth.NewProfile()
	sylva, _ := regBob.Get("sylva")
	otherAccept, _, _, err := AcceptOffer(offerCode, profCarol, "sylva", sylva, idCarol, "@carol", filepath.Join(tmp, "trades-carol"), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := CompleteTrade(otherAccept, profAlice, regAlice, alicePacks, idAlice, aliceTrades, now.Add(3*time.Minute)); err == nil {
		t.Fatalf("expected replay CompleteTrade with a different acceptCode to fail")
	}

	// Step 4: Bob verifies HMF1 (SHA256(nonce_a) == commit_a) & receives Alice's Astra
	resBob, err := FinishTrade(finCode, profBob, regBob, bobPacks, bobTrades, now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("FinishTrade: %v", err)
	}
	if resBob.ReceivedSpecies != "astra" || resBob.OriginalTrainer != "@alice" || profBob.TotalTrades != 1 {
		t.Fatalf("unexpected Bob trade result: %+v (totalTrades=%d)", resBob, profBob.TotalTrades)
	}
	// Both sides MUST derive the exact same cryptographic trade seed!
	if resAlice.Mutation.TradeSeedHex != resBob.Mutation.TradeSeedHex {
		t.Fatalf("trade seed mismatch: alice=%s bob=%s", resAlice.Mutation.TradeSeedHex, resBob.Mutation.TradeSeedHex)
	}
	if profBob.EnsureSpecies("astra").Nickname != "StarFox" {
		t.Fatalf("expected nickname preserved across trade, got %q", profBob.EnsureSpecies("astra").Nickname)
	}
	if profAlice.EnsureSpecies("pyro").Personality != "feisty" {
		t.Fatalf("expected personality 'feisty' preserved across trade, got %q", profAlice.EnsureSpecies("pyro").Personality)
	}
	if _, ok := profBob.Achievements["first_trade"]; !ok {
		t.Fatalf("expected first_trade achievement unlocked for Bob")
	}
	// Anti-replay on Bob side.
	if _, err := FinishTrade(finCode, profBob, regBob, bobPacks, bobTrades, now.Add(4*time.Minute)); err == nil {
		t.Fatalf("expected replay FinishTrade to fail")
	}
}

func TestAntiCheatRejectsTamperedNonceA(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	reg := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))
	profAlice := growth.NewProfile()
	profBob := growth.NewProfile()
	profBob.ActiveSpecies = "sylva"

	astra, _ := reg.Get("astra")
	sylva, _ := reg.Get("sylva")

	offerCode, sessA, err := CreateOffer(profAlice, "astra", astra, idAlice, "@alice", filepath.Join(tmp, "ta"), now)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	_, _, sessB, err := AcceptOffer(offerCode, profBob, "sylva", sylva, idBob, "@bob", filepath.Join(tmp, "tb"), now)
	if err != nil {
		t.Fatalf("AcceptOffer: %v", err)
	}

	// Malicious Alice tries to sign a DIFFERENT nonce_a to cherry-pick a Chroma mutation!
	forgedFin := FinalizeEnvelope{
		Version:         ProtocolVersion,
		TradeID:         sessA.TradeID,
		NonceA:          "deadbeefdeadbeefdeadbeefdeadbeef",
		NonceB:          sessB.NonceB,
		OfferDigest:     sessB.OfferDigest,
		AcceptDigest:    sessB.AcceptDigest,
		FromHandle:      "@alice",
		FromPubKey:      idAlice.PubKeyB64,
		ResponderPubKey: idBob.PubKeyB64,
		CreatedAt:       now.Format(time.RFC3339),
	}
	sig, err := signEnvelope(idAlice.PrivateKey, forgedFin)
	if err != nil {
		t.Fatalf("signEnvelope: %v", err)
	}
	forgedFin.Signature = sig
	forgedCode, err := encodeTradeCode(PrefixFinalize, forgedFin)
	if err != nil {
		t.Fatalf("encodeTradeCode: %v", err)
	}

	// Bob MUST reject because SHA256(forged nonce_a) != commit_a!
	_, err = FinishTrade(forgedCode, profBob, reg, filepath.Join(tmp, "pb"), filepath.Join(tmp, "tb"), now.Add(time.Minute))
	if err == nil || !strings.Contains(err.Error(), "anti-cheat") {
		t.Fatalf("expected anti-cheat commit_a mismatch rejection, got err=%v", err)
	}
}

func TestCustomWorkshopSpeciesTransfersAndInstallsSandboxPack(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))

	// Create a valid minimal custom species for Alice.
	custom := &sprite.Theme{
		ThemeMetadata: sprite.ThemeMetadata{
			Name:        "volt_fox",
			DisplayName: "Volt Fox",
			Element:     "volt",
			Locomotion:  "walker",
			RenderMode:  sprite.RenderModePixel,
			Width:       4,
			Height:      2,
			Source:      sprite.SourceCustom,
		},
		Palette: map[string]string{
			".": "transparent",
			"O": "#141824",
			"Y": "#FACC15",
		},
		States: map[sprite.BuddyState]sprite.StateAnimation{
			sprite.StateIdle: {
				FPS: 2,
				Frames: []sprite.Frame{{
					Pixels: []string{
						".OO.",
						"OYYO",
						"OYYO",
						".OO.",
					},
				}},
			},
		},
	}
	if err := forge.StampTheme(custom, idAlice, "@alice", "Pixel Lab", "test", now); err != nil {
		t.Fatalf("StampTheme: %v", err)
	}
	normCustom, err := sprite.NormalizeTheme(custom)
	if err != nil {
		t.Fatalf("NormalizeTheme: %v", err)
	}
	normCustom.Source = sprite.SourceCustom

	regAlice := sprite.NewRegistry()
	_ = regAlice.Register(normCustom)
	regBob := sprite.NewRegistry() // Bob does NOT have volt_fox yet!

	profAlice := growth.NewProfile()
	profAlice.ActiveSpecies = "volt_fox"
	profBob := growth.NewProfile()
	profBob.ActiveSpecies = "astra"
	astra, _ := regBob.Get("astra")

	offerCode, _, err := CreateOffer(profAlice, "volt_fox", normCustom, idAlice, "@alice", filepath.Join(tmp, "ta"), now)
	if err != nil {
		t.Fatalf("CreateOffer custom: %v", err)
	}
	acceptCode, _, _, err := AcceptOffer(offerCode, profBob, "astra", astra, idBob, "@bob", filepath.Join(tmp, "tb"), now)
	if err != nil {
		t.Fatalf("AcceptOffer custom: %v", err)
	}
	finCode, _, err := CompleteTrade(acceptCode, profAlice, regAlice, filepath.Join(tmp, "pa"), idAlice, filepath.Join(tmp, "ta"), now)
	if err != nil {
		t.Fatalf("CompleteTrade custom: %v", err)
	}
	bobPacks := filepath.Join(tmp, "pb")
	resBob, err := FinishTrade(finCode, profBob, regBob, bobPacks, filepath.Join(tmp, "tb"), now)
	if err != nil {
		t.Fatalf("FinishTrade custom: %v", err)
	}
	if resBob.InstalledPack == "" {
		t.Fatalf("expected Bob to auto-install embedded custom pack")
	}
	if _, ok := regBob.Get("volt_fox"); !ok {
		t.Fatalf("expected volt_fox registered in Bob's registry after trade")
	}
	if sp := profBob.EnsureSpecies("volt_fox"); sp.CreatorHandle != "@alice" || sp.OriginalTrainer != "@alice" {
		t.Fatalf("expected creator & OT lineage preserved on Bob's volt_fox, got %+v", sp)
	}
}

func TestEvaluateTradeMutationDeterministicAndChromaRange(t *testing.T) {
	recv := CreatureSnapshot{Species: "pyro", Element: "flame", GenomeHash: "sha256:aaa"}
	off := CreatureSnapshot{Species: "astra", Element: "cosmic", GenomeHash: "sha256:bbb"}

	chromaCount := 0
	for i := 0; i < 200; i++ {
		seed := DeriveTradeSeed("tr-sim", "nonceA", string(rune('a'+i%26))+json.Number(string(rune('0'+i%10))).String(), recv.GenomeHash, off.GenomeHash)
		mut := EvaluateTradeMutation(seed, recv, off, "for-initiator")
		if mut.ChromaTriggered {
			chromaCount++
			if mut.ChromaHueShift < 105 || mut.ChromaHueShift > 285 {
				t.Fatalf("chroma hue shift %d outside vibrant range [105, 285]", mut.ChromaHueShift)
			}
		}
	}
	if chromaCount == 0 || chromaCount == 200 {
		t.Fatalf("expected stochastic Chroma distribution (~20%%), got %d/200", chromaCount)
	}
}

func TestLANDirectRoomEndToEndHandshake(t *testing.T) {
	tmp := t.TempDir()
	regAlice := sprite.NewRegistry()
	regBob := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))

	profAlice := growth.NewProfile()
	profAlice.ActiveSpecies = "astra"
	profBob := growth.NewProfile()
	profBob.ActiveSpecies = "sylva"

	type readyInfo struct {
		addr  string
		token string
	}
	readyCh := make(chan readyInfo, 1)
	hostDone := make(chan struct {
		res *TradeResult
		err error
	}, 1)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	go func() {
		res, err := HostLANTrade(ctx, LANHostOptions{
			ListenAddr: "127.0.0.1:0",
			Profile:    profAlice,
			Registry:   regAlice,
			Species:    "astra",
			Identity:   idAlice,
			Handle:     "@alice",
			PacksDir:   filepath.Join(tmp, "pa"),
			TradesDir:  filepath.Join(tmp, "ta"),
			Timeout:    8 * time.Second,
			OnReady: func(connectAddr, roomToken, _ string) {
				readyCh <- readyInfo{addr: connectAddr, token: roomToken}
			},
		})
		hostDone <- struct {
			res *TradeResult
			err error
		}{res: res, err: err}
	}()

	var info readyInfo
	select {
	case info = <-readyCh:
	case hd := <-hostDone:
		t.Fatalf("HostLANTrade exited before ready: res=%+v err=%v", hd.res, hd.err)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for HostLANTrade ready: %v", ctx.Err())
	}
	if _, err := JoinLANTrade(ctx, LANJoinOptions{
		PeerAddr:  info.addr,
		RoomToken: "WRONG1",
		Profile:   profBob,
		Registry:  regBob,
		Species:   "sylva",
		Identity:  idBob,
		Handle:    "@bob",
		PacksDir:  filepath.Join(tmp, "pb"),
		TradesDir: filepath.Join(tmp, "tb"),
	}); err == nil {
		t.Fatalf("expected invalid LAN room token to fail")
	}

	// Correct room token completes full signed Commit-Reveal trade!
	bobRes, err := JoinLANTrade(ctx, LANJoinOptions{
		PeerAddr:  info.addr,
		RoomToken: info.token,
		Profile:   profBob,
		Registry:  regBob,
		Species:   "sylva",
		Identity:  idBob,
		Handle:    "@bob",
		PacksDir:  filepath.Join(tmp, "pb"),
		TradesDir: filepath.Join(tmp, "tb"),
	})
	if err != nil {
		t.Fatalf("JoinLANTrade: %v", err)
	}
	hostOut := <-hostDone
	if hostOut.err != nil {
		t.Fatalf("HostLANTrade: %v", hostOut.err)
	}
	if hostOut.res.ReceivedSpecies != "sylva" || bobRes.ReceivedSpecies != "astra" {
		t.Fatalf("unexpected LAN swap: host=%+v bob=%+v", hostOut.res, bobRes)
	}
	if hostOut.res.Mutation.TradeSeedHex != bobRes.Mutation.TradeSeedHex {
		t.Fatalf("LAN trade seed mismatch: %s vs %s", hostOut.res.Mutation.TradeSeedHex, bobRes.Mutation.TradeSeedHex)
	}
}

func TestFinalizeCodeCannotBeReusedAcrossResponders(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	reg := sprite.NewRegistry()

	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))
	idCarol, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "carol.key"))

	profAlice, profBob, profCarol := growth.NewProfile(), growth.NewProfile(), growth.NewProfile()
	astra, _ := reg.Get("astra")
	pyro, _ := reg.Get("pyro")
	sylva, _ := reg.Get("sylva")

	offerCode, _, err := CreateOffer(profAlice, "astra", astra, idAlice, "@alice", filepath.Join(tmp, "ta"), now)
	if err != nil {
		t.Fatal(err)
	}
	acceptBob, _, _, err := AcceptOffer(offerCode, profBob, "pyro", pyro, idBob, "@bob", filepath.Join(tmp, "tb"), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := AcceptOffer(offerCode, profCarol, "sylva", sylva, idCarol, "@carol", filepath.Join(tmp, "tc"), now); err != nil {
		t.Fatal(err)
	}

	finForBob, _, err := CompleteTrade(acceptBob, profAlice, reg, filepath.Join(tmp, "pa"), idAlice, filepath.Join(tmp, "ta"), now)
	if err != nil {
		t.Fatal(err)
	}
	// Carol MUST NOT be able to settle using Bob's finalize code!
	if _, err := FinishTrade(finForBob, profCarol, reg, filepath.Join(tmp, "pc"), filepath.Join(tmp, "tc"), now); err == nil {
		t.Fatalf("expected Carol to be blocked from reusing Bob's finalize code")
	}
	// Bob finishes cleanly.
	if _, err := FinishTrade(finForBob, profBob, reg, filepath.Join(tmp, "pb"), filepath.Join(tmp, "tb"), now); err != nil {
		t.Fatalf("expected Bob to finish trade cleanly: %v", err)
	}
}

func TestStagedSettlementRecoversAfterInterruptedSaveAndBlocksOversizedProfile(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	reg := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))
	profAlice, profBob := growth.NewProfile(), growth.NewProfile()
	astra, _ := reg.Get("astra")
	pyro, _ := reg.Get("pyro")

	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	offerCode, _, err := CreateOffer(profAlice, "astra", astra, idAlice, "@alice", ta, now)
	if err != nil {
		t.Fatal(err)
	}
	acceptCode, _, _, err := AcceptOffer(offerCode, profBob, "pyro", pyro, idBob, "@bob", tb, now)
	if err != nil {
		t.Fatal(err)
	}

	fin1, res1, err := CompleteTradeStaged(acceptCode, profAlice, reg, filepath.Join(tmp, "pa"), idAlice, ta, now)
	if err != nil {
		t.Fatalf("CompleteTradeStaged first call: %v", err)
	}
	profAliceRetry := growth.NewProfile()
	fin2, _, err := CompleteTradeStaged(acceptCode, profAliceRetry, reg, filepath.Join(tmp, "pa"), idAlice, ta, now)
	if err != nil || fin2 != fin1 {
		t.Fatalf("expected idempotent staged recovery: fin1=%q fin2=%q err=%v", fin1, fin2, err)
	}
	if err := CommitTradeSession(ta, res1.TradeID); err != nil {
		t.Fatal(err)
	}
	// Exact same acceptCode after commit returns cached finalize code idempotently (no double credit).
	fin3, _, err := CompleteTradeStaged(acceptCode, profAliceRetry, reg, filepath.Join(tmp, "pa"), idAlice, ta, now)
	if err != nil || fin3 != fin1 {
		t.Fatalf("expected idempotent finalize resend after CommitTradeSession: fin3=%q err=%v", fin3, err)
	}
	// Different acceptCode for the same trade MUST be rejected as replay!
	idOther, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "other-staged.key"))
	otherAcc, _, _, err := AcceptOffer(offerCode, growth.NewProfile(), "pyro", pyro, idOther, "@other", filepath.Join(tmp, "to"), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := CompleteTradeStaged(otherAcc, profAliceRetry, reg, filepath.Join(tmp, "pa"), idAlice, ta, now); err == nil {
		t.Fatalf("expected different acceptCode replay blocked after CommitTradeSession")
	}

	huge := growth.NewProfile()
	huge.EnsureSpecies("astra").MutationTag = strings.Repeat("A", growth.MaxProfileBytes+1024)
	if err := growth.SaveProfileAtomic(filepath.Join(tmp, "huge.json"), huge); err == nil {
		t.Fatalf("expected SaveProfileAtomic to reject oversized profile")
	}
}

func TestUnifiedSettlementIdempotentWhenProfileAlreadySaved(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	reg := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))

	profAlicePath := filepath.Join(tmp, "alice-profile.json")
	profBobPath := filepath.Join(tmp, "bob-profile.json")
	profAlice := growth.NewProfile()
	profAlice.ActiveSpecies = "astra"
	profBob := growth.NewProfile()
	profBob.ActiveSpecies = "pyro"
	profBob.EnsureSpecies("pyro").Nutrients = growth.Nutrients{Compute: 10, Craft: 5}
	if err := growth.SaveProfileAtomic(profAlicePath, profAlice); err != nil {
		t.Fatal(err)
	}
	if err := growth.SaveProfileAtomic(profBobPath, profBob); err != nil {
		t.Fatal(err)
	}

	astra, _ := reg.Get("astra")
	pyro, _ := reg.Get("pyro")
	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	offerCode, _, err := CreateOffer(profAlice, "astra", astra, idAlice, "@alice", ta, now)
	if err != nil {
		t.Fatal(err)
	}
	acceptCode, _, _, err := AcceptOffer(offerCode, profBob, "pyro", pyro, idBob, "@bob", tb, now)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate crash AFTER profile.json was saved with the applied trade, while
	// trade session remained in "settling" status!
	fin1, res1, err := CompleteTradeStaged(acceptCode, profAlice, reg, filepath.Join(tmp, "pa"), idAlice, ta, now)
	if err != nil {
		t.Fatalf("CompleteTradeStaged: %v", err)
	}
	if err := growth.SaveProfileAtomic(profAlicePath, profAlice); err != nil {
		t.Fatal(err)
	}
	xpBeforeRetry := profAlice.EnsureSpecies("pyro").TotalXP
	nutrientsBeforeRetry := profAlice.EnsureSpecies("pyro").Nutrients.Compute
	tradesBeforeRetry := profAlice.TotalTrades

	// Retry via CompleteTradeToProfile MUST return the exact same FinalCode,
	// commit the session, and NOT double-credit TotalTrades, XP, or Nutrients!
	fin2, _, updatedAlice, err := CompleteTradeToProfile(acceptCode, profAlicePath, reg, filepath.Join(tmp, "pa"), idAlice, ta, now)
	if err != nil {
		t.Fatalf("CompleteTradeToProfile recovery: %v", err)
	}
	if fin2 != fin1 {
		t.Fatalf("expected original finalize code on recovery: got %q != %q", fin2, fin1)
	}
	if updatedAlice.TotalTrades != tradesBeforeRetry ||
		updatedAlice.EnsureSpecies("pyro").TotalXP != xpBeforeRetry ||
		updatedAlice.EnsureSpecies("pyro").Nutrients.Compute != nutrientsBeforeRetry {
		t.Fatalf("recovery double-credited profile! trades=%d(want %d) xp=%d(want %d) compute=%d(want %d)",
			updatedAlice.TotalTrades, tradesBeforeRetry,
			updatedAlice.EnsureSpecies("pyro").TotalXP, xpBeforeRetry,
			updatedAlice.EnsureSpecies("pyro").Nutrients.Compute, nutrientsBeforeRetry)
	}
	if !updatedAlice.HasAppliedTrade(res1.TradeID) {
		t.Fatalf("expected AppliedTradeIDs to record %s", res1.TradeID)
	}

	// Same recovery guarantee on Bob's side via FinishTradeToProfile!
	if _, _, err := FinishTradeToProfile(fin2, profBobPath, reg, filepath.Join(tmp, "pb"), tb, now); err != nil {
		t.Fatalf("FinishTradeToProfile: %v", err)
	}
	reloadedBob, err := growth.LoadProfile(profBobPath)
	if err != nil || reloadedBob.TotalTrades != 1 || !reloadedBob.HasAppliedTrade(res1.TradeID) {
		t.Fatalf("unexpected Bob profile after FinishTradeToProfile: %+v err=%v", reloadedBob, err)
	}
}

func TestLANTradePreservesConcurrentHookXPAndEnforcesTLSPinning(t *testing.T) {
	tmp := t.TempDir()
	regAlice := sprite.NewRegistry()
	regBob := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))

	profAlicePath := filepath.Join(tmp, "alice-prof.json")
	profBobPath := filepath.Join(tmp, "bob-prof.json")
	profAlice := growth.NewProfile()
	profAlice.ActiveSpecies = "astra"
	profBob := growth.NewProfile()
	profBob.ActiveSpecies = "sylva"
	_ = growth.SaveProfileAtomic(profAlicePath, profAlice)
	_ = growth.SaveProfileAtomic(profBobPath, profBob)

	type readyInfo struct {
		addr  string
		token string
	}
	readyCh := make(chan readyInfo, 1)
	hostDone := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	go func() {
		_, err := HostLANTrade(ctx, LANHostOptions{
			ListenAddr:  "127.0.0.1:0",
			Profile:     profAlice,
			ProfilePath: profAlicePath,
			Registry:    regAlice,
			Species:     "astra",
			Identity:    idAlice,
			Handle:      "@alice",
			PacksDir:    filepath.Join(tmp, "pa"),
			TradesDir:   filepath.Join(tmp, "ta"),
			Timeout:     8 * time.Second,
			OnReady: func(connectAddr, roomToken, _ string) {
				readyCh <- readyInfo{addr: connectAddr, token: roomToken}
			},
		})
		hostDone <- err
	}()

	var info readyInfo
	select {
	case info = <-readyCh:
	case herr := <-hostDone:
		t.Fatalf("HostLANTrade exited before ready: %v", herr)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for HostLANTrade ready: %v", ctx.Err())
	}

	// While LAN host is waiting, simulate a hook writing new XP/turns to Alice's profile.json!
	astra, _ := regAlice.Get("astra")
	if _, err := growth.UpdateProfileAtomic(profAlicePath, func(p *growth.Profile) (bool, error) {
		t0 := time.Now()
		growth.RecordEvent(p, adapter.Event{Source: adapter.SourceClaude, State: sprite.StateWorking, TerminalSessionID: "s1"}, astra, t0)
		growth.RecordEvent(p, adapter.Event{Source: adapter.SourceClaude, State: sprite.StateIdle, TerminalSessionID: "s1"}, astra, t0.Add(10*time.Second))
		return true, nil
	}); err != nil {
		t.Fatalf("concurrent hook UpdateProfileAtomic: %v", err)
	}

	// Plaintext http:// and tampered cert fingerprint MUST both be rejected!
	if _, err := JoinLANTrade(ctx, LANJoinOptions{
		PeerAddr:    "http://" + info.addr,
		RoomToken:   info.token,
		ProfilePath: profBobPath,
		Registry:    regBob,
		Species:     "sylva",
		Identity:    idBob,
		Handle:      "@bob",
		PacksDir:    filepath.Join(tmp, "pb"),
		TradesDir:   filepath.Join(tmp, "tb"),
	}); err == nil {
		t.Fatalf("expected plaintext http:// LAN trade to be rejected")
	}
	parts := strings.SplitN(info.token, "-", 2)
	wrongPinToken := parts[0] + "-" + strings.Repeat("0", lanCertPinHexLen)
	if _, err := JoinLANTrade(ctx, LANJoinOptions{
		PeerAddr:    info.addr,
		RoomToken:   wrongPinToken,
		ProfilePath: profBobPath,
		Registry:    regBob,
		Species:     "sylva",
		Identity:    idBob,
		Handle:      "@bob",
		PacksDir:    filepath.Join(tmp, "pb"),
		TradesDir:   filepath.Join(tmp, "tb"),
	}); err == nil {
		t.Fatalf("expected mismatched TLS cert fingerprint to be rejected")
	}

	// Redirect server must NEVER receive redirected room token!
	evilHit := false
	evilSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer evilSrv.Close()
	redirSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evilSrv.URL+"/steal", http.StatusTemporaryRedirect)
	}))
	defer redirSrv.Close()
	// Check redirect policy directly on buildPinnedLANHTTPClient.
	pinnedClient := buildPinnedLANHTTPClient(nil, make([]byte, lanCertPinBytes))
	if err := pinnedClient.CheckRedirect(&http.Request{}, []*http.Request{{}}); err == nil {
		t.Fatalf("expected LAN HTTP client to refuse redirects")
	}
	_ = evilHit

	// Real pinned TLS 1.3 handshake completes cleanly AND preserves Alice's concurrent hook XP!
	if _, err := JoinLANTrade(ctx, LANJoinOptions{
		PeerAddr:    info.addr,
		RoomToken:   info.token,
		Profile:     profBob,
		ProfilePath: profBobPath,
		Registry:    regBob,
		Species:     "sylva",
		Identity:    idBob,
		Handle:      "@bob",
		PacksDir:    filepath.Join(tmp, "pb"),
		TradesDir:   filepath.Join(tmp, "tb"),
	}); err != nil {
		t.Fatalf("JoinLANTrade: %v", err)
	}
	if err := <-hostDone; err != nil {
		t.Fatalf("HostLANTrade: %v", err)
	}

	reloadedAlice, err := growth.LoadProfile(profAlicePath)
	if err != nil {
		t.Fatal(err)
	}
	if reloadedAlice.TotalTurns < 1 || reloadedAlice.EnsureSpecies("astra").TotalXP == 0 {
		t.Fatalf("concurrent hook progress was clobbered by LAN trade host! profile=%+v", reloadedAlice)
	}
	if reloadedAlice.TotalTrades != 1 || reloadedAlice.ActiveSpecies != "sylva" {
		t.Fatalf("expected LAN trade applied on top of latest profile: %+v", reloadedAlice)
	}
}

func TestAcceptOfferRejectsDifferentOfferAndPackCollisionKeepsSignature(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	regAlice := sprite.NewRegistry()
	regBob := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))
	idOther, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "other.key"))

	// 1. AcceptOffer must refuse overwriting a pending session with a different offer for the same TradeID!
	astra, _ := regAlice.Get("astra")
	pyro, _ := regBob.Get("pyro")
	profA, profB := growth.NewProfile(), growth.NewProfile()
	offer1, sessA, err := CreateOffer(profA, "astra", astra, idAlice, "@alice", filepath.Join(tmp, "ta"), now)
	if err != nil {
		t.Fatal(err)
	}
	tb := filepath.Join(tmp, "tb")
	if _, _, _, err := AcceptOffer(offer1, profB, "pyro", pyro, idBob, "@bob", tb, now); err != nil {
		t.Fatalf("first AcceptOffer: %v", err)
	}
	// Craft a different signed offer reusing the exact same TradeID!
	evilEnv := OfferEnvelope{
		Version:    ProtocolVersion,
		TradeID:    sessA.TradeID,
		CommitA:    ComputeCommit("different-nonce"),
		FromHandle: "@other",
		FromPubKey: idOther.PubKeyB64,
		Creature:   sessA.MyCreature,
		CreatedAt:  now.UTC().Format(time.RFC3339),
	}
	sig, _ := signEnvelope(idOther.PrivateKey, evilEnv)
	evilEnv.Signature = sig
	evilOffer, _ := encodeTradeCode(PrefixOffer, evilEnv)
	if _, _, _, err := AcceptOffer(evilOffer, profB, "pyro", pyro, idBob, "@bob", tb, now); err == nil {
		t.Fatalf("expected AcceptOffer to refuse overwriting existing session with different offer")
	}

	// 2. Custom pack slug collision stores LocalAlias without mutating signed Name!
	makeCustom := func(pixelChar, hexColor string, id *forge.CreatorIdentity, handle string) *sprite.Theme {
		th := &sprite.Theme{
			ThemeMetadata: sprite.ThemeMetadata{
				Name:        "shared_fox",
				DisplayName: "SharedFox",
				Element:     "volt",
				Locomotion:  "walker",
				RenderMode:  sprite.RenderModePixel,
				Width:       4,
				Height:      2,
			},
			Palette: map[string]string{".": "transparent", pixelChar: hexColor},
			States: map[sprite.BuddyState]sprite.StateAnimation{
				sprite.StateIdle: {FPS: 2, Frames: []sprite.Frame{{Pixels: []string{"....", "." + pixelChar + pixelChar + ".", "." + pixelChar + pixelChar + ".", "...."}}}},
			},
		}
		norm, err := sprite.NormalizeTheme(th)
		if err != nil {
			t.Fatal(err)
		}
		if err := forge.StampTheme(norm, id, handle, "Lab", "test", now); err != nil {
			t.Fatal(err)
		}
		return norm
	}

	bobPacksDir := filepath.Join(tmp, "bob-packs")
	localFox := makeCustom("A", "#FF5500", idBob, "@bob")
	if err := forge.SaveThemePack(filepath.Join(bobPacksDir, "shared_fox.json"), localFox); err != nil {
		t.Fatal(err)
	}
	aliceFox := makeCustom("B", "#4CE0C5", idAlice, "@alice")
	_ = regAlice.Register(aliceFox)
	profA2, profB2 := growth.NewProfile(), growth.NewProfile()
	profA2.ActiveSpecies = "shared_fox"
	ta2, tb2 := filepath.Join(tmp, "ta2"), filepath.Join(tmp, "tb2")

	offC, _, err := CreateOffer(profA2, "shared_fox", aliceFox, idAlice, "@alice", ta2, now)
	if err != nil {
		t.Fatal(err)
	}
	accC, _, _, err := AcceptOffer(offC, profB2, "pyro", pyro, idBob, "@bob", tb2, now)
	if err != nil {
		t.Fatal(err)
	}
	finC, _, err := CompleteTrade(accC, profA2, regAlice, filepath.Join(tmp, "alice-packs"), idAlice, ta2, now)
	if err != nil {
		t.Fatal(err)
	}
	resB, err := FinishTrade(finC, profB2, regBob, bobPacksDir, tb2, now)
	if err != nil {
		t.Fatalf("FinishTrade custom collision: %v", err)
	}
	if resB.InstalledPack == "" || !strings.HasPrefix(filepath.Base(resB.InstalledPack), "shared_fox-") {
		t.Fatalf("expected disambiguated pack filename, got %q", resB.InstalledPack)
	}
	reloaded, err := sprite.LoadThemeFile(resB.InstalledPack)
	if err != nil {
		t.Fatalf("reload disambiguated pack: %v", err)
	}
	if reloaded.Name != "shared_fox" || reloaded.LocalAlias == "" || reloaded.EffectiveSlug() != resB.ReceivedSpecies {
		t.Fatalf("expected signed Name intact and LocalAlias set: name=%q alias=%q recv=%q", reloaded.Name, reloaded.LocalAlias, resB.ReceivedSpecies)
	}
	if ok, verr := forge.VerifyThemeSignature(reloaded); verr != nil || !ok {
		t.Fatalf("reloaded colliding custom pack signature FAILED: ok=%v err=%v", ok, verr)
	}
}

func TestTradeBlocksUnsignedPackForeignAliasBadNutrientsAndIdentityMismatch(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	reg := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))
	idWrong, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "wrong.key"))

	// 1. Unsigned custom pack (no Ed25519 creator signature) MUST be rejected!
	unsignedPack := `{"name":"fake_bug","displayName":"FakeBug","element":"volt","locomotion":"walker","renderMode":"pixel","width":4,"height":2,"palette":{".":"transparent","A":"#4CE0C5"},"states":{"idle":{"fps":2,"frames":[{"pixels":["....",".AA.",".AA.","...."]}]}}}`
	if err := validateCreatureSnapshot(&CreatureSnapshot{
		Species:        "fake_bug",
		Level:          1,
		Stage:          1,
		CustomPackJSON: []byte(unsignedPack),
	}); err == nil {
		t.Fatalf("expected unsigned custom pack to be rejected")
	}

	// 2. Custom pack declaring foreign local_alias MUST be rejected!
	signedTh := &sprite.Theme{
		ThemeMetadata: sprite.ThemeMetadata{
			Name:        "alias_bug",
			DisplayName: "AliasBug",
			Element:     "volt",
			Locomotion:  "walker",
			RenderMode:  sprite.RenderModePixel,
			Width:       4,
			Height:      2,
		},
		Palette: map[string]string{".": "transparent", "A": "#4CE0C5"},
		States: map[sprite.BuddyState]sprite.StateAnimation{
			sprite.StateIdle: {FPS: 2, Frames: []sprite.Frame{{Pixels: []string{"....", ".AA.", ".AA.", "...."}}}},
		},
	}
	norm, _ := sprite.NormalizeTheme(signedTh)
	if err := forge.StampTheme(norm, idAlice, "@alice", "Lab", "test", now); err != nil {
		t.Fatal(err)
	}
	norm.LocalAlias = "astra"
	aliasBytes, _ := json.Marshal(norm)
	if err := validateCreatureSnapshot(&CreatureSnapshot{
		Species:        "alias_bug",
		Level:          1,
		Stage:          1,
		GenomeHash:     norm.GenomeHash,
		CustomPackJSON: aliasBytes,
	}); err == nil {
		t.Fatalf("expected custom pack with foreign local_alias to be rejected")
	}

	// 3. Negative & extreme nutrient bounds MUST be rejected and Nutrients.Add must saturate safely!
	if err := validateCreatureSnapshot(&CreatureSnapshot{
		Species:   "astra",
		Level:     1,
		Stage:     1,
		Nutrients: growth.Nutrients{Compute: -5},
	}); err == nil {
		t.Fatalf("expected negative nutrients to be rejected")
	}
	if err := validateCreatureSnapshot(&CreatureSnapshot{
		Species:   "astra",
		Level:     1,
		Stage:     1,
		Nutrients: growth.Nutrients{Compute: growth.MaxNutrientValue + 1},
	}); err == nil {
		t.Fatalf("expected excessive nutrients to be rejected")
	}
	n := growth.Nutrients{Compute: 100}
	n.Add(growth.Nutrients{Compute: -50})
	if n.Compute != 100 {
		t.Fatalf("negative nutrient delta reduced progress: got %d", n.Compute)
	}
	n.Add(growth.Nutrients{Compute: growth.MaxNutrientValue})
	if n.Compute != growth.MaxNutrientValue {
		t.Fatalf("nutrient add did not saturate at MaxNutrientValue: got %d", n.Compute)
	}

	// 4. CompleteTradeToProfile MUST reject a mismatched initiator identity key!
	astra, _ := reg.Get("astra")
	pyro, _ := reg.Get("pyro")
	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	profAPath := filepath.Join(tmp, "a.json")
	profA := growth.NewProfile()
	_ = growth.SaveProfileAtomic(profAPath, profA)
	off, _, err := CreateOffer(profA, "astra", astra, idAlice, "@alice", ta, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, _, _, err := AcceptOffer(off, growth.NewProfile(), "pyro", pyro, idBob, "@bob", tb, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := CompleteTradeToProfile(acc, profAPath, reg, filepath.Join(tmp, "pa"), idWrong, ta, now); err == nil {
		t.Fatalf("expected CompleteTradeToProfile to reject mismatched creator identity key")
	}
}

func TestLANHostDeliveryPendingWithoutACKAndResumeWithoutDoubleCredit(t *testing.T) {
	tmp := t.TempDir()
	regAlice := sprite.NewRegistry()
	regBob := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))

	profAlicePath := filepath.Join(tmp, "alice-prof.json")
	profBobPath := filepath.Join(tmp, "bob-prof.json")
	profAlice := growth.NewProfile()
	profAlice.ActiveSpecies = "astra"
	profBob := growth.NewProfile()
	profBob.ActiveSpecies = "sylva"
	_ = growth.SaveProfileAtomic(profAlicePath, profAlice)
	_ = growth.SaveProfileAtomic(profBobPath, profBob)

	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	pa, pb := filepath.Join(tmp, "pa"), filepath.Join(tmp, "pb")

	type readyInfo struct {
		addr    string
		token   string
		tradeID string
	}
	readyCh := make(chan readyInfo, 1)
	hostDone := make(chan error, 1)

	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel1()
	go func() {
		_, err := HostLANTrade(ctx1, LANHostOptions{
			ListenAddr:  "127.0.0.1:0",
			ProfilePath: profAlicePath,
			Registry:    regAlice,
			Species:     "astra",
			Identity:    idAlice,
			Handle:      "@alice",
			PacksDir:    pa,
			TradesDir:   ta,
			Timeout:     800 * time.Millisecond,
			OnReady: func(connectAddr, roomToken, tradeID string) {
				readyCh <- readyInfo{addr: connectAddr, token: roomToken, tradeID: tradeID}
			},
		})
		hostDone <- err
	}()

	var info readyInfo
	select {
	case info = <-readyCh:
	case herr := <-hostDone:
		t.Fatalf("HostLANTrade exited before ready: %v", herr)
	case <-ctx1.Done():
		t.Fatalf("timed out waiting for HostLANTrade ready: %v", ctx1.Err())
	}
	secret, pin, err := parseLANPairingToken(info.token)
	if err != nil {
		t.Fatal(err)
	}
	client := buildPinnedLANHTTPClient(nil, pin)

	// Bob fetches offer & submits accept, then SIMULATES DISCONNECT before sending /v1/ack!
	reqOff, _ := http.NewRequestWithContext(ctx1, http.MethodGet, "https://"+info.addr+"/v1/offer", nil)
	reqOff.Header.Set(roomTokenHeader, secret)
	respOff, err := client.Do(reqOff)
	if err != nil {
		t.Fatal(err)
	}
	var offResp lanOfferResponse
	_ = json.NewDecoder(respOff.Body).Decode(&offResp)
	_ = respOff.Body.Close()

	sylva, _ := regBob.Get("sylva")
	accCode, _, _, err := AcceptOffer(offResp.OfferCode, profBob, "sylva", sylva, idBob, "@bob", tb, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	accBody, _ := json.Marshal(lanAcceptRequest{AcceptCode: accCode})
	reqAcc, _ := http.NewRequestWithContext(ctx1, http.MethodPost, "https://"+info.addr+"/v1/accept", bytes.NewReader(accBody))
	reqAcc.Header.Set("Content-Type", "application/json")
	reqAcc.Header.Set(roomTokenHeader, secret)
	respAcc, err := client.Do(reqAcc)
	if err != nil {
		t.Fatal(err)
	}
	var accResp lanAcceptResponse
	_ = json.NewDecoder(respAcc.Body).Decode(&accResp)
	_ = respAcc.Body.Close()

	// Host MUST return DeliveryPendingError (NOT nil!) when room expires without /v1/ack!
	hostErr := <-hostDone
	var pendingErr *DeliveryPendingError
	if !errors.As(hostErr, &pendingErr) {
		t.Fatalf("expected DeliveryPendingError without /v1/ack, got %v", hostErr)
	}
	if pendingErr.TradeID != info.tradeID || pendingErr.FinalCode != accResp.FinalizeCode {
		t.Fatalf("unexpected DeliveryPendingError payload: %+v", pendingErr)
	}

	// GetFinalizeCode retrieves original HMF1 with DeliveryConfirmed == false.
	gotCode, sess, err := GetFinalizeCode(ta, info.tradeID)
	if err != nil || gotCode != accResp.FinalizeCode || sess.DeliveryConfirmed {
		t.Fatalf("GetFinalizeCode mismatch: codeOk=%v confirmed=%v err=%v", gotCode == accResp.FinalizeCode, sess != nil && sess.DeliveryConfirmed, err)
	}

	// Now Alice re-opens a resume delivery room for info.tradeID; Bob joins cleanly,
	// persists Bob's profile, sends /v1/ack, and Alice's TotalTrades stays 1 (no double credit)!
	readyCh2 := make(chan readyInfo, 1)
	hostDone2 := make(chan error, 1)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	go func() {
		_, err := HostLANTrade(ctx2, LANHostOptions{
			ListenAddr:    "127.0.0.1:0",
			ProfilePath:   profAlicePath,
			ResumeTradeID: info.tradeID,
			Registry:      regAlice,
			Identity:      idAlice,
			Handle:        "@alice",
			PacksDir:      pa,
			TradesDir:     ta,
			Timeout:       4 * time.Second,
			OnReady: func(connectAddr, roomToken, tradeID string) {
				readyCh2 <- readyInfo{addr: connectAddr, token: roomToken, tradeID: tradeID}
			},
		})
		hostDone2 <- err
	}()
	var info2 readyInfo
	select {
	case info2 = <-readyCh2:
	case herr := <-hostDone2:
		t.Fatalf("HostLANTrade resume exited before ready: %v", herr)
	case <-ctx2.Done():
		t.Fatalf("timed out waiting for HostLANTrade resume ready: %v", ctx2.Err())
	}
	if _, err := JoinLANTrade(ctx2, LANJoinOptions{
		PeerAddr:    info2.addr,
		RoomToken:   info2.token,
		ProfilePath: profBobPath,
		Registry:    regBob,
		Species:     "sylva",
		Identity:    idBob,
		Handle:      "@bob",
		PacksDir:    pb,
		TradesDir:   tb,
	}); err != nil {
		t.Fatalf("JoinLANTrade resume: %v", err)
	}
	if err := <-hostDone2; err != nil {
		t.Fatalf("HostLANTrade resume failed: %v", err)
	}

	_, sessAfter, err := GetFinalizeCode(ta, info.tradeID)
	if err != nil || !sessAfter.DeliveryConfirmed {
		t.Fatalf("expected DeliveryConfirmed=true after resume ACK, got %+v err=%v", sessAfter, err)
	}
	reloadedAlice, _ := growth.LoadProfile(profAlicePath)
	reloadedBob, _ := growth.LoadProfile(profBobPath)
	if reloadedAlice.TotalTrades != 1 || reloadedBob.TotalTrades != 1 {
		t.Fatalf("unexpected trade counts after resume: alice=%d bob=%d", reloadedAlice.TotalTrades, reloadedBob.TotalTrades)
	}
}

func TestOfficialExampleDLCSpeciesTradeEndToEndAndUnsignedFailsFast(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	sampleDir := filepath.Join("..", "..", "examples", "dlc", "insect_micro")
	dlcRoot := filepath.Join(tmp, "dlc")
	if _, err := sprite.InstallDLCBundle(sampleDir, dlcRoot); err != nil {
		t.Fatalf("InstallDLCBundle(insect_micro): %v", err)
	}
	regAlice := sprite.NewRegistry()
	sprite.LoadDLCsIntoRegistry(regAlice, dlcRoot, nil)
	regBob := sprite.NewRegistry()

	mantis, ok := regAlice.Get("prism_mantis")
	if !ok {
		t.Fatalf("expected prism_mantis loaded from official example DLC")
	}
	pyro, _ := regBob.Get("pyro")
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))
	profA, profB := growth.NewProfile(), growth.NewProfile()
	profA.ActiveSpecies = "prism_mantis"
	profB.ActiveSpecies = "pyro"

	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	off, _, err := CreateOffer(profA, "prism_mantis", mantis, idAlice, "@alice", ta, now)
	if err != nil {
		t.Fatalf("CreateOffer(prism_mantis): %v", err)
	}
	acc, _, _, err := AcceptOffer(off, profB, "pyro", pyro, idBob, "@bob", tb, now)
	if err != nil {
		t.Fatalf("AcceptOffer(prism_mantis): %v", err)
	}
	fin, _, err := CompleteTrade(acc, profA, regAlice, filepath.Join(tmp, "pa"), idAlice, ta, now)
	if err != nil {
		t.Fatalf("CompleteTrade(prism_mantis): %v", err)
	}
	resB, err := FinishTrade(fin, profB, regBob, filepath.Join(tmp, "pb"), tb, now)
	if err != nil || resB.ReceivedSpecies != "prism_mantis" {
		t.Fatalf("FinishTrade(prism_mantis): res=%+v err=%v", resB, err)
	}

	// Unsigned custom theme MUST fail fast at CreateOffer (never emitting an unreceivable offer)!
	unsigned, _ := sprite.NormalizeTheme(&sprite.Theme{
		ThemeMetadata: sprite.ThemeMetadata{
			Name:        "unsigned_bug",
			DisplayName: "Unsigned",
			Element:     "volt",
			RenderMode:  sprite.RenderModePixel,
			Width:       4,
			Height:      2,
			Source:      sprite.SourceCustom,
		},
		Palette: map[string]string{".": "transparent", "A": "#4CE0C5"},
		States: map[sprite.BuddyState]sprite.StateAnimation{
			sprite.StateIdle: {FPS: 2, Frames: []sprite.Frame{{Pixels: []string{"....", ".AA.", ".AA.", "...."}}}},
		},
	})
	if _, _, err := CreateOffer(profA, "unsigned_bug", unsigned, idAlice, "@alice", filepath.Join(tmp, "tu"), now); err == nil {
		t.Fatalf("expected unsigned custom pack to fail fast at CreateOffer")
	}
}

func TestSettlingTradeBlocksFinalizeCodeExportAndLANResumeUntilSettled(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 12, 2, 0, 0, 0, time.UTC)
	reg := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))

	profA, profB := growth.NewProfile(), growth.NewProfile()
	profA.ActiveSpecies = "astra"
	profB.ActiveSpecies = "pyro"
	astra, _ := reg.Get("astra")
	pyro, _ := reg.Get("pyro")

	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	off, offSess, err := CreateOffer(profA, "astra", astra, idAlice, "@alice", ta, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, _, _, err := AcceptOffer(off, profB, "pyro", pyro, idBob, "@bob", tb, now)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate Alice's profile persistence failing (corrupt/unreadable profile file)
	// AFTER staging the trade session as "settling" with FinalCode!
	badProfPath := filepath.Join(tmp, "corrupt-profile.json")
	if err := os.WriteFile(badProfPath, []byte("{broken json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := CompleteTradeToProfile(acc, badProfPath, reg, filepath.Join(tmp, "pa"), idAlice, ta, now); err == nil {
		t.Fatalf("expected CompleteTradeToProfile to fail on corrupt profile")
	}

	// Session is now "settling" with FinalCode populated; GetFinalizeCode & LAN resume MUST reject it!
	if code, _, err := GetFinalizeCode(ta, offSess.TradeID); err == nil || code != "" {
		t.Fatalf("GetFinalizeCode must reject settling session before profile save, got code=%q err=%v", code, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := HostLANTrade(ctx, LANHostOptions{
		ListenAddr:    "127.0.0.1:0",
		ResumeTradeID: offSess.TradeID,
		Registry:      reg,
		Identity:      idAlice,
		Handle:        "@alice",
		PacksDir:      filepath.Join(tmp, "pa"),
		TradesDir:     ta,
	}); err == nil {
		t.Fatalf("HostLANTrade --resume must reject settling session")
	}

	// Once Alice finishes idempotent local settlement on a valid profile, GetFinalizeCode succeeds!
	goodProfPath := filepath.Join(tmp, "good-profile.json")
	_ = growth.SaveProfileAtomic(goodProfPath, profA)
	finCode, _, updated, err := CompleteTradeToProfile(acc, goodProfPath, reg, filepath.Join(tmp, "pa"), idAlice, ta, now)
	if err != nil || finCode == "" || updated.TotalTrades != 1 {
		t.Fatalf("idempotent recovery failed: err=%v codeEmpty=%v trades=%v", err, finCode == "", updated)
	}
	gotCode, gotSess, err := GetFinalizeCode(ta, offSess.TradeID)
	if err != nil || gotCode != finCode || gotSess.Status != "completed" {
		t.Fatalf("GetFinalizeCode after completion failed: err=%v match=%v sess=%+v", err, gotCode == finCode, gotSess)
	}
}

func TestLANBothSidesSettledLostACKRecoversIdempotently(t *testing.T) {
	tmp := t.TempDir()
	regAlice, regBob := sprite.NewRegistry(), sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))

	profAlicePath := filepath.Join(tmp, "alice-prof.json")
	profBobPath := filepath.Join(tmp, "bob-prof.json")
	profAlice, profBob := growth.NewProfile(), growth.NewProfile()
	profAlice.ActiveSpecies = "astra"
	profBob.ActiveSpecies = "sylva"
	_ = growth.SaveProfileAtomic(profAlicePath, profAlice)
	_ = growth.SaveProfileAtomic(profBobPath, profBob)

	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	pa, pb := filepath.Join(tmp, "pa"), filepath.Join(tmp, "pb")

	type readyInfo struct {
		addr, token, tradeID string
	}
	readyCh := make(chan readyInfo, 1)
	hostDone := make(chan error, 1)

	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel1()
	go func() {
		_, err := HostLANTrade(ctx1, LANHostOptions{
			ListenAddr:  "127.0.0.1:0",
			ProfilePath: profAlicePath,
			Registry:    regAlice,
			Species:     "astra",
			Identity:    idAlice,
			Handle:      "@alice",
			PacksDir:    pa,
			TradesDir:   ta,
			Timeout:     800 * time.Millisecond,
			OnReady: func(connectAddr, roomToken, tradeID string) {
				readyCh <- readyInfo{addr: connectAddr, token: roomToken, tradeID: tradeID}
			},
		})
		hostDone <- err
	}()

	var info readyInfo
	select {
	case info = <-readyCh:
	case herr := <-hostDone:
		t.Fatalf("HostLANTrade exited before ready: %v", herr)
	case <-ctx1.Done():
		t.Fatalf("timed out waiting for HostLANTrade ready: %v", ctx1.Err())
	}
	secret, pin, err := parseLANPairingToken(info.token)
	if err != nil {
		t.Fatal(err)
	}
	client := buildPinnedLANHTTPClient(nil, pin)

	reqOff, _ := http.NewRequestWithContext(ctx1, http.MethodGet, "https://"+info.addr+"/v1/offer", nil)
	reqOff.Header.Set(roomTokenHeader, secret)
	respOff, err := client.Do(reqOff)
	if err != nil {
		t.Fatal(err)
	}
	var offResp lanOfferResponse
	_ = json.NewDecoder(respOff.Body).Decode(&offResp)
	_ = respOff.Body.Close()

	sylva, _ := regBob.Get("sylva")
	accCode, _, _, err := AcceptOffer(offResp.OfferCode, profBob, "sylva", sylva, idBob, "@bob", tb, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	accBody, _ := json.Marshal(lanAcceptRequest{AcceptCode: accCode})
	reqAcc, _ := http.NewRequestWithContext(ctx1, http.MethodPost, "https://"+info.addr+"/v1/accept", bytes.NewReader(accBody))
	reqAcc.Header.Set("Content-Type", "application/json")
	reqAcc.Header.Set(roomTokenHeader, secret)
	respAcc, err := client.Do(reqAcc)
	if err != nil {
		t.Fatal(err)
	}
	var accResp lanAcceptResponse
	_ = json.NewDecoder(respAcc.Body).Decode(&accResp)
	_ = respAcc.Body.Close()

	// Bob ALSO completes local settlement (status="completed", profile saved),
	// then loses network right before POST /v1/ack!
	if _, _, err := FinishTradeToProfile(accResp.FinalizeCode, profBobPath, regBob, pb, tb, time.Now().UTC()); err != nil {
		t.Fatalf("Bob FinishTradeToProfile: %v", err)
	}

	var pendingErr *DeliveryPendingError
	if herr := <-hostDone; !errors.As(herr, &pendingErr) {
		t.Fatalf("expected DeliveryPendingError, got %v", herr)
	}

	// Alice resumes room; Bob rejoins even though Bob is ALREADY completed ->
	// must idempotently re-ACK without replay error and without double-crediting!
	readyCh2 := make(chan readyInfo, 1)
	hostDone2 := make(chan error, 1)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	go func() {
		_, err := HostLANTrade(ctx2, LANHostOptions{
			ListenAddr:    "127.0.0.1:0",
			ProfilePath:   profAlicePath,
			ResumeTradeID: info.tradeID,
			Registry:      regAlice,
			Identity:      idAlice,
			Handle:        "@alice",
			PacksDir:      pa,
			TradesDir:     ta,
			Timeout:       4 * time.Second,
			OnReady: func(connectAddr, roomToken, tradeID string) {
				readyCh2 <- readyInfo{addr: connectAddr, token: roomToken, tradeID: tradeID}
			},
		})
		hostDone2 <- err
	}()
	var info2 readyInfo
	select {
	case info2 = <-readyCh2:
	case herr := <-hostDone2:
		t.Fatalf("HostLANTrade resume exited before ready: %v", herr)
	case <-ctx2.Done():
		t.Fatalf("timed out waiting for HostLANTrade resume ready: %v", ctx2.Err())
	}
	resBob, err := JoinLANTrade(ctx2, LANJoinOptions{
		PeerAddr:    info2.addr,
		RoomToken:   info2.token,
		ProfilePath: profBobPath,
		Registry:    regBob,
		Species:     "sylva",
		Identity:    idBob,
		Handle:      "@bob",
		PacksDir:    pb,
		TradesDir:   tb,
	})
	if err != nil || resBob == nil || resBob.TradeID != info.tradeID {
		t.Fatalf("JoinLANTrade re-ACK for already-completed responder failed: res=%+v err=%v", resBob, err)
	}
	if herr := <-hostDone2; herr != nil {
		t.Fatalf("HostLANTrade resume failed after re-ACK: %v", herr)
	}

	_, sessAfter, err := GetFinalizeCode(ta, info.tradeID)
	if err != nil || !sessAfter.DeliveryConfirmed {
		t.Fatalf("expected DeliveryConfirmed=true after re-ACK, got sess=%+v err=%v", sessAfter, err)
	}
	reloadedAlice, _ := growth.LoadProfile(profAlicePath)
	reloadedBob, _ := growth.LoadProfile(profBobPath)
	if reloadedAlice.TotalTrades != 1 || reloadedBob.TotalTrades != 1 {
		t.Fatalf("unexpected trade counts after re-ACK: alice=%d bob=%d", reloadedAlice.TotalTrades, reloadedBob.TotalTrades)
	}
}

func TestAliasedCustomSpeciesTradesAliasGrowthWhilePreservingSignedName(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 12, 2, 30, 0, 0, time.UTC)
	idCreator, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "creator.key"))
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))

	aliased, err := sprite.NormalizeTheme(&sprite.Theme{
		ThemeMetadata: sprite.ThemeMetadata{
			Name:        "prism_mantis",
			LocalAlias:  "prism_mantis-a1b2c3d4",
			DisplayName: "Prism Mantis Alt",
			Element:     "volt",
			RenderMode:  sprite.RenderModePixel,
			Width:       4,
			Height:      2,
			Source:      sprite.SourceCustom,
		},
		Palette: map[string]string{".": "transparent", "A": "#4CE0C5"},
		States: map[sprite.BuddyState]sprite.StateAnimation{
			sprite.StateIdle: {FPS: 2, Frames: []sprite.Frame{{Pixels: []string{"....", ".AA.", ".AA.", "...."}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := forge.StampTheme(aliased, idCreator, "@creator", "test", "test", now); err != nil {
		t.Fatal(err)
	}

	prof := growth.NewProfile()
	origProg := prof.EnsureSpecies("prism_mantis")
	origProg.Level = 3
	origProg.Stage = 1
	aliasProg := prof.EnsureSpecies("prism_mantis-a1b2c3d4")
	aliasProg.Level = 17
	aliasProg.Stage = 2
	aliasProg.Nickname = "AliasKing"

	// Even if a caller passes theme.Name instead of EffectiveSlug(), BuildCreatureSnapshot
	// MUST resolve local growth progress using theme.EffectiveSlug()!
	_, sess, err := CreateOffer(prof, aliased.Name, aliased, idAlice, "@alice", filepath.Join(tmp, "ta"), now)
	if err != nil {
		t.Fatalf("CreateOffer(aliased): %v", err)
	}
	if sess.MyCreature.Level != 17 || sess.MyCreature.Stage != 2 || sess.MyCreature.Nickname != "AliasKing" {
		t.Fatalf("expected aliased species growth (Lv.17 S2 AliasKing), got Lv.%d S%d %q",
			sess.MyCreature.Level, sess.MyCreature.Stage, sess.MyCreature.Nickname)
	}
	if sess.MyCreature.Species != "prism_mantis" {
		t.Fatalf("expected canonical signed species name prism_mantis in outbound payload, got %q", sess.MyCreature.Species)
	}
	var embedded sprite.Theme
	if err := json.Unmarshal(sess.MyCreature.CustomPackJSON, &embedded); err != nil {
		t.Fatalf("unmarshal embedded pack: %v", err)
	}
	if embedded.LocalAlias != "" {
		t.Fatalf("outbound custom pack must strip LocalAlias, got %q", embedded.LocalAlias)
	}
	if verified, verr := forge.VerifyThemeSignature(&embedded); verr != nil || !verified {
		t.Fatalf("embedded aliased pack signature failed: verified=%v err=%v", verified, verr)
	}
}

func TestSettlingTradePersistsAcceptCodeAndResumesWithoutPeerCode(t *testing.T) {
	tmp := t.TempDir()
	now := time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)
	reg := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))

	profA, profB := growth.NewProfile(), growth.NewProfile()
	profA.ActiveSpecies = "astra"
	profB.ActiveSpecies = "pyro"
	astra, _ := reg.Get("astra")
	pyro, _ := reg.Get("pyro")

	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	pa, pb := filepath.Join(tmp, "pa"), filepath.Join(tmp, "pb")

	off, offSess, err := CreateOffer(profA, "astra", astra, idAlice, "@alice", ta, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, _, _, err := AcceptOffer(off, profB, "pyro", pyro, idBob, "@bob", tb, now)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate host profile persistence failing while entering "settling".
	badProfPath := filepath.Join(tmp, "corrupt-profile.json")
	if err := os.WriteFile(badProfPath, []byte("{corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := CompleteTradeToProfile(acc, badProfPath, reg, pa, idAlice, ta, now); err == nil {
		t.Fatalf("expected CompleteTradeToProfile failure on corrupt profile")
	}

	// Verify AcceptCode was persisted when entering settling, while GetFinalizeCode still blocks export.
	if _, _, err := GetFinalizeCode(ta, offSess.TradeID); err == nil {
		t.Fatalf("GetFinalizeCode must refuse while settling")
	}

	// Even if LAN room closed and host does NOT have peer's accept code anymore,
	// ResumeSettlingTradeToProfile recovers cleanly using the persisted verified AcceptCode!
	goodProfPath := filepath.Join(tmp, "alice-recovered.json")
	if err := growth.SaveProfileAtomic(goodProfPath, profA); err != nil {
		t.Fatal(err)
	}
	finCode, resA, updatedA, err := ResumeSettlingTradeToProfile(offSess.TradeID, goodProfPath, reg, pa, idAlice, ta, now)
	if err != nil || finCode == "" || resA == nil || updatedA.TotalTrades != 1 {
		t.Fatalf("ResumeSettlingTradeToProfile failed: err=%v finEmpty=%v res=%+v trades=%v", err, finCode == "", resA, updatedA)
	}

	// Calling ResumeSettlingTradeToProfile a second time is strictly idempotent (zero double-credit!).
	finCode2, _, updatedA2, err := ResumeSettlingTradeToProfile(offSess.TradeID, goodProfPath, reg, pa, idAlice, ta, now)
	if err != nil || finCode2 != finCode || updatedA2.TotalTrades != 1 {
		t.Fatalf("repeat ResumeSettlingTradeToProfile not idempotent: err=%v same=%v trades=%v", err, finCode2 == finCode, updatedA2)
	}

	// Bob verifies the recovered finalize code and completes his side cleanly!
	bobProfPath := filepath.Join(tmp, "bob.json")
	_ = growth.SaveProfileAtomic(bobProfPath, profB)
	resB, updatedB, err := FinishTradeToProfile(finCode, bobProfPath, reg, pb, tb, now)
	if err != nil || resB.ReceivedSpecies != "astra" || updatedB.TotalTrades != 1 {
		t.Fatalf("Bob FinishTradeToProfile after host resume failed: err=%v res=%+v trades=%v", err, resB, updatedB)
	}
}

func TestRejectsLegacyNyxoFinalCodeExportAndResume(t *testing.T) {
	tmp := t.TempDir()
	tradesDir := filepath.Join(tmp, "trades")
	idAlice, err := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	if err != nil {
		t.Fatal(err)
	}
	sess := &TradeSession{
		TradeID:   "LEGACY01",
		Role:      "initiator",
		Status:    "completed",
		MyPubKey:  idAlice.PubKeyB64,
		FinalCode: "NXF1.legacy-payload",
		SettledResult: &TradeResult{
			TradeID: "LEGACY01",
		},
	}
	if err := saveTradeSession(tradesDir, sess); err != nil {
		t.Fatal(err)
	}
	if _, _, err := GetFinalizeCode(tradesDir, "LEGACY01"); err == nil {
		t.Fatalf("GetFinalizeCode MUST reject legacy NXF1. code")
	}
	profPath := filepath.Join(tmp, "prof.json")
	_ = growth.SaveProfileAtomic(profPath, growth.NewProfile())
	if _, _, _, err := ResumeSettlingTradeToProfile("LEGACY01", profPath, sprite.NewRegistry(), filepath.Join(tmp, "p"), idAlice, tradesDir, time.Now().UTC()); err == nil {
		t.Fatalf("ResumeSettlingTradeToProfile MUST reject legacy NXF1. code")
	}
}

func TestLANSettlingOverflowCloseRoomAndResume(t *testing.T) {
	// Reproduces real >128 KiB profile overflow during LAN settlement, room close,
	// profile cleanup, and HostLANTrade --resume recovery without needing peer's
	// original accept code again (Codex v0.8.1 §4.1 recommended regression).
	tmp := t.TempDir()
	regA := sprite.NewRegistry()
	regB := sprite.NewRegistry()
	idAlice, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "alice.key"))
	idBob, _ := forge.EnsureCreatorIdentity(filepath.Join(tmp, "bob.key"))
	ta, tb := filepath.Join(tmp, "ta"), filepath.Join(tmp, "tb")
	pa, pb := filepath.Join(tmp, "pa"), filepath.Join(tmp, "pb")

	// Build a valid Alice profile right near the 128 KiB limit so adding a traded
	// species entry triggers a genuine MaxProfileFileBytes persistence failure!
	profAlicePath := filepath.Join(tmp, "alice.json")
	profAlice := growth.NewProfile()
	profAlice.ActiveSpecies = "astra"
	padIdx := 0
	for {
		key := fmt.Sprintf("pad_%05d_%s", padIdx, strings.Repeat("x", 160))
		profAlice.Achievements[key] = time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
		raw, _ := json.MarshalIndent(profAlice, "", "  ")
		if len(raw)+1 > 128*1024-120 {
			delete(profAlice.Achievements, key)
			break
		}
		padIdx++
	}
	if err := growth.SaveProfileAtomic(profAlicePath, profAlice); err != nil {
		t.Fatalf("save near-limit Alice profile: %v", err)
	}
	origAliceBytes, err := os.ReadFile(profAlicePath)
	if err != nil {
		t.Fatal(err)
	}

	profBobPath := filepath.Join(tmp, "bob.json")
	profBob := growth.NewProfile()
	profBob.ActiveSpecies = "sylva"
	if err := growth.SaveProfileAtomic(profBobPath, profBob); err != nil {
		t.Fatal(err)
	}

	type readyInfo struct{ addr, token, tradeID string }
	readyCh := make(chan readyInfo, 1)
	hostErrCh := make(chan error, 1)
	ctx1, cancel1 := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel1()

	go func() {
		_, err := HostLANTrade(ctx1, LANHostOptions{
			ListenAddr:  "127.0.0.1:0",
			Profile:     profAlice,
			ProfilePath: profAlicePath,
			Registry:    regA,
			Species:     "astra",
			Identity:    idAlice,
			Handle:      "@alice",
			PacksDir:    pa,
			TradesDir:   ta,
			Timeout:     8 * time.Second,
			OnReady: func(connectAddr, roomToken, tradeID string) {
				readyCh <- readyInfo{addr: connectAddr, token: roomToken, tradeID: tradeID}
			},
		})
		hostErrCh <- err
	}()

	var info readyInfo
	select {
	case info = <-readyCh:
	case herr := <-hostErrCh:
		t.Fatalf("HostLANTrade exited before ready: %v", herr)
	case <-ctx1.Done():
		t.Fatalf("timed out waiting for HostLANTrade ready: %v", ctx1.Err())
	}
	// Bob joins; Alice's profile overflows >128 KiB -> settling saved, room fails & closes!
	_, joinErr := JoinLANTrade(ctx1, LANJoinOptions{
		PeerAddr:    info.addr,
		RoomToken:   info.token,
		ProfilePath: profBobPath,
		Registry:    regB,
		Species:     "sylva",
		Identity:    idBob,
		Handle:      "@bob",
		PacksDir:    pb,
		TradesDir:   tb,
	})
	if joinErr == nil {
		t.Fatalf("expected initial LAN join to fail when host profile overflows 128 KiB")
	}
	cancel1()
	if err := <-hostErrCh; err == nil {
		t.Fatalf("expected initial HostLANTrade to fail when profile overflows 128 KiB")
	}

	// Original near-limit profile must be untouched, and GetFinalizeCode must still block!
	afterFailBytes, _ := os.ReadFile(profAlicePath)
	if string(afterFailBytes) != string(origAliceBytes) {
		t.Fatalf("Alice profile was mutated despite overflow failure")
	}
	if _, _, err := GetFinalizeCode(ta, info.tradeID); err == nil {
		t.Fatalf("GetFinalizeCode must refuse while in settling status")
	}

	// Now free space in Alice's profile and resume the LAN room by tradeID ONLY!
	cleanAlice := growth.NewProfile()
	cleanAlice.ActiveSpecies = "astra"
	if err := growth.SaveProfileAtomic(profAlicePath, cleanAlice); err != nil {
		t.Fatal(err)
	}

	readyCh2 := make(chan readyInfo, 1)
	hostResCh := make(chan *TradeResult, 1)
	hostErrCh2 := make(chan error, 1)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel2()

	go func() {
		res, err := HostLANTrade(ctx2, LANHostOptions{
			ListenAddr:    "127.0.0.1:0",
			ResumeTradeID: info.tradeID,
			ProfilePath:   profAlicePath,
			Registry:      regA,
			Identity:      idAlice,
			Handle:        "@alice",
			PacksDir:      pa,
			TradesDir:     ta,
			Timeout:       8 * time.Second,
			OnReady: func(connectAddr, roomToken, tradeID string) {
				readyCh2 <- readyInfo{addr: connectAddr, token: roomToken, tradeID: tradeID}
			},
		})
		hostResCh <- res
		hostErrCh2 <- err
	}()

	var info2 readyInfo
	select {
	case info2 = <-readyCh2:
	case herr := <-hostErrCh2:
		t.Fatalf("HostLANTrade resume exited before ready: %v", herr)
	case <-ctx2.Done():
		t.Fatalf("timed out waiting for HostLANTrade resume ready: %v", ctx2.Err())
	}
	bobRes, err := JoinLANTrade(ctx2, LANJoinOptions{
		PeerAddr:    info2.addr,
		RoomToken:   info2.token,
		ProfilePath: profBobPath,
		Registry:    regB,
		Species:     "sylva",
		Identity:    idBob,
		Handle:      "@bob",
		PacksDir:    pb,
		TradesDir:   tb,
	})
	if err != nil {
		t.Fatalf("Bob JoinLANTrade on resumed room failed: %v", err)
	}
	if err := <-hostErrCh2; err != nil {
		t.Fatalf("HostLANTrade resume failed: %v", err)
	}
	hostRes := <-hostResCh
	if hostRes == nil || bobRes == nil {
		t.Fatalf("expected confirmed resumed LAN trade: host=%+v bob=%+v", hostRes, bobRes)
	}

	finalAlice, err := growth.LoadProfile(profAlicePath)
	if err != nil || finalAlice.TotalTrades != 1 || !finalAlice.HasAppliedTrade(info.tradeID) {
		t.Fatalf("unexpected Alice profile after LAN resume: trades=%d err=%v", finalAlice.TotalTrades, err)
	}
	finalBob, err := growth.LoadProfile(profBobPath)
	if err != nil || finalBob.TotalTrades != 1 || !finalBob.HasAppliedTrade(info.tradeID) {
		t.Fatalf("unexpected Bob profile after LAN resume: trades=%d err=%v", finalBob.TotalTrades, err)
	}
}
