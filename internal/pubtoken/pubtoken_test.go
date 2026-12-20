package pubtoken

import (
	"strings"
	"testing"
	"time"
)

func TestMintVerifyRoundTrip(t *testing.T) {
	tok, err := Mint("key-0123456789", Claims{Action: "publish", Slug: "demo", DeploymentID: "d1"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := Verify("key-0123456789", tok)
	if err != nil || claims.Action != "publish" || claims.Slug != "demo" || claims.DeploymentID != "d1" {
		t.Fatalf("claims=%+v err=%v", claims, err)
	}
	if _, err := Verify("wrong-key", tok); err == nil {
		t.Fatal("wrong key accepted")
	}
	parts := strings.Split(tok, ".")
	if _, err := Verify("key-0123456789", parts[0]+"."+parts[1]+"x"); err == nil {
		t.Fatal("tampered signature accepted")
	}
	expired, _ := Mint("key-0123456789", Claims{Action: "publish", Slug: "demo"}, -time.Minute)
	if _, err := Verify("key-0123456789", expired); err == nil {
		t.Fatal("expired token accepted")
	}
	if _, err := Verify("key-0123456789", "garbage"); err == nil {
		t.Fatal("garbage accepted")
	}
}
