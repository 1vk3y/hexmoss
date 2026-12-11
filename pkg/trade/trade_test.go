package trade

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1vk3y/nyxo/pkg/forge"
	"github.com/1vk3y/nyxo/pkg/growth"
	"github.com/1vk3y/nyxo/pkg/sprite"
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

	// Step 1: Alice creates signed offer code NXO1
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

	// Step 2: Bob verifies offer (even with whitespace/linebreaks!) & creates NXA1
	wrappedOffer := offerCode[:20] + "\n  " + offerCode[20:]
	acceptCode, parsedOffer, _, err := AcceptOffer(wrappedOffer, profBob, "pyro", pyro, idBob, "@bob", bobTrades, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("AcceptOffer: %v", err)
	}
	if parsedOffer.TradeID != offerSess.TradeID {
		t.Fatalf("parsed trade_id %q != %q", parsedOffer.TradeID, offerSess.TradeID)
	}

	// Step 3: Alice completes trade & outputs NXF1 finalize code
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

	// Anti-replay: Alice cannot re-apply the same NXA1 twice.
	if _, _, err := CompleteTrade(acceptCode, profAlice, regAlice, alicePacks, idAlice, aliceTrades, now.Add(3*time.Minute)); err == nil {
		t.Fatalf("expected replay CompleteTrade to fail")
	}

	// Step 4: Bob verifies NXF1 (SHA256(nonce_a) == commit_a) & receives Alice's Astra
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

	info := <-readyCh

	// Wrong room token must be rejected with 401.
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
	if _, _, err := CompleteTradeStaged(acceptCode, profAliceRetry, reg, filepath.Join(tmp, "pa"), idAlice, ta, now); err == nil {
		t.Fatalf("expected replay blocked after CommitTradeSession")
	}

	huge := growth.NewProfile()
	huge.EnsureSpecies("astra").MutationTag = strings.Repeat("A", growth.MaxProfileBytes+1024)
	if err := growth.SaveProfileAtomic(filepath.Join(tmp, "huge.json"), huge); err == nil {
		t.Fatalf("expected SaveProfileAtomic to reject oversized profile")
	}
}
