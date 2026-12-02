// Command signkey manages the Ed25519 key that signs the update manifests
// (schema: see the package comment of internal/update).
//
//	go run ./tools/signkey -gen -out /home/claude/glass-forge-signing.key
//	    new key pair: private key written to -out (PEM PKCS#8, mode 0600,
//	    never overwritten), public key printed in hex for internal/update
//	go run ./tools/signkey -pub -key FILE
//	    prints the public key (hex) of a private key file
//	go run ./tools/signkey -sign beta.json -key FILE
//	    writes beta.json.sig: base64 of the Ed25519 signature of the exact
//	    bytes of beta.json, followed by "\n"
//	go run ./tools/signkey -verify beta.json [-sig beta.json.sig] [-pubhex HEX | -key FILE]
//	    checks the signature, by default against the public keys embedded in
//	    internal/update (the ones the shipped clients trust)
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"glassforge/internal/update"
)

func main() {
	gen := flag.Bool("gen", false, "generate a new key pair (with -out)")
	out := flag.String("out", "", "private key file to create (-gen) or signature file to write (-sign; default <file>.sig)")
	pub := flag.Bool("pub", false, "print the public key of -key")
	sign := flag.String("sign", "", "manifest to sign")
	verify := flag.String("verify", "", "manifest to verify")
	sigPath := flag.String("sig", "", "signature file (default <manifest>.sig)")
	keyPath := flag.String("key", "", "private key file")
	pubHex := flag.String("pubhex", "", "public key (hex) for -verify instead of the embedded ones")
	flag.Parse()

	var err error
	switch {
	case *gen:
		err = doGen(*out)
	case *pub:
		err = doPub(*keyPath)
	case *sign != "":
		err = doSign(*sign, *keyPath, *out)
	case *verify != "":
		err = doVerify(*verify, *sigPath, *keyPath, *pubHex)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "signkey:", err)
		os.Exit(1)
	}
}

func doGen(path string) error {
	if path == "" {
		return errors.New("-gen needs -out <private key file>")
	}
	pk, sk, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(sk)
	if err != nil {
		return err
	}
	date := time.Now().UTC().Format("2006-01-02")
	text := "# Glass Forge - private key signing the update manifests (Ed25519).\n" +
		"# NEVER commit, share or copy it into a repository. Keep an offline backup.\n" +
		"# Created: " + date + "\n" +
		"# Public key (hex): " + hex.EncodeToString(pk) + "\n" +
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err // O_EXCL: an existing key is never overwritten
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Printf("private key: %s\npublic key (hex, created %s): %s\n", path, date, hex.EncodeToString(pk))
	return nil
}

func loadKey(path string) (ed25519.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("-key <private key file> missing")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b) // skips the leading comment lines
	if blk == nil || blk.Type != "PRIVATE KEY" {
		return nil, fmt.Errorf("%s: no PEM PRIVATE KEY block", path)
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	sk, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%s: not an Ed25519 key", path)
	}
	return sk, nil
}

func doPub(keyPath string) error {
	sk, err := loadKey(keyPath)
	if err != nil {
		return err
	}
	fmt.Println(hex.EncodeToString(sk.Public().(ed25519.PublicKey)))
	return nil
}

func doSign(manifest, keyPath, out string) error {
	sk, err := loadKey(keyPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	if out == "" {
		out = manifest + ".sig"
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(sk, data)) + "\n"
	if err := os.WriteFile(out, []byte(sig), 0o644); err != nil {
		return err
	}
	fmt.Printf("signed %s -> %s (public key %s)\n", manifest, out, hex.EncodeToString(sk.Public().(ed25519.PublicKey)))
	return nil
}

func doVerify(manifest, sigPath, keyPath, pubHex string) error {
	data, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	if sigPath == "" {
		sigPath = manifest + ".sig"
	}
	sig, err := os.ReadFile(sigPath)
	if err != nil {
		return err
	}
	keys := []string(nil) // nil: the keys embedded in internal/update
	switch {
	case pubHex != "":
		keys = []string{pubHex}
	case keyPath != "":
		sk, err := loadKey(keyPath)
		if err != nil {
			return err
		}
		keys = []string{hex.EncodeToString(sk.Public().(ed25519.PublicKey))}
	}
	if err := update.VerifySignature(data, sig, keys); err != nil {
		return err
	}
	fmt.Printf("signature OK: %s\n", manifest)
	return nil
}
