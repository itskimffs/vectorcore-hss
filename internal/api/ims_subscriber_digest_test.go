// Added by itskimffs (2026-11), see NOTICE: SIP Digest for subscribers without a SIM.
// This file is part of vectorcore-hss, licensed under the Apache License,
// Version 2.0 (see LICENSE).

package api

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"testing"

	"github.com/svinson1121/vectorcore-hss/internal/models"
)

const digestIMPI = "15550100101@ims.mnc001.mcc001.3gppnetwork.org"

func ha1(impi, realm, password string) string {
	sum := md5.Sum([]byte(impi + ":" + realm + ":" + password))
	return hex.EncodeToString(sum[:])
}

// A SIP Digest subscriber is made with a password, which becomes HA1 over the IMPI's realm and is never stored; the web
// UI's form, which knows neither impi nor HA1, keeps them on an update.
func TestIMSSubscriberSIPDigest(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	want := ha1(digestIMPI, "ims.mnc001.mcc001.3gppnetwork.org", "hemmelig")

	out, err := s.createIMSSubscriber(ctx, &IMSSubscriberCreateInput{Body: &models.IMSSubscriber{MSISDN: "15550100101",
		IMPI: ptr(" " + digestIMPI + " "), DigestPassword: "hemmelig"}})
	if err != nil {
		t.Fatal(err)
	}
	id := out.Body.IMSSubscriberID
	got, _ := s.getIMSSubscriber(ctx, &IMSSubscriberIDInput{ID: id})
	if got.Body.IMPI == nil || *got.Body.IMPI != digestIMPI || got.Body.DigestHA1 == nil || *got.Body.DigestHA1 != want ||
		got.Body.DigestPassword != "" || !got.Body.UsesSIPDigest() {
		t.Fatalf("created: %+v", got.Body)
	}

	// The form's PUT: msisdn, imsi, ifc profile.
	if _, err := s.updateIMSSubscriber(ctx, &IMSSubscriberUpdateInput{ID: id, Body: &models.IMSSubscriber{MSISDN: "15550100101", IMSI: ptr("")}}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.getIMSSubscriber(ctx, &IMSSubscriberIDInput{ID: id})
	if got.Body.IMPI == nil || *got.Body.IMPI != digestIMPI || got.Body.DigestHA1 == nil || *got.Body.DigestHA1 != want {
		t.Fatalf("after the form's PUT: %+v", got.Body)
	}

	// A new IMPI needs a new password.
	if _, err := s.updateIMSSubscriber(ctx, &IMSSubscriberUpdateInput{ID: id, Body: &models.IMSSubscriber{MSISDN: "15550100101",
		IMPI: ptr("ny@ims.mnc001.mcc001.3gppnetwork.org")}}); err == nil {
		t.Fatal("new impi without a password: no error")
	}
	// A HA1 is taken as given, in lower case.
	upper := "0123456789ABCDEF0123456789ABCDEF"
	if _, err := s.updateIMSSubscriber(ctx, &IMSSubscriberUpdateInput{ID: id, Body: &models.IMSSubscriber{MSISDN: "15550100101", DigestHA1: &upper}}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.getIMSSubscriber(ctx, &IMSSubscriberIDInput{ID: id})
	if *got.Body.DigestHA1 != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("HA1: %v", *got.Body.DigestHA1)
	}
	// An empty impi ends SIP Digest, HA1 and all.
	if _, err := s.updateIMSSubscriber(ctx, &IMSSubscriberUpdateInput{ID: id, Body: &models.IMSSubscriber{MSISDN: "15550100101", IMPI: ptr("")}}); err != nil {
		t.Fatal(err)
	}
	got, _ = s.getIMSSubscriber(ctx, &IMSSubscriberIDInput{ID: id})
	if got.Body.IMPI != nil || got.Body.DigestHA1 != nil {
		t.Fatalf("after clearing: %+v", got.Body)
	}

	for name, sub := range map[string]*models.IMSSubscriber{
		"impi without @":     {MSISDN: "15550100102", IMPI: ptr("15550100102"), DigestPassword: "x"},
		"impi without realm": {MSISDN: "15550100102", IMPI: ptr("15550100102@"), DigestPassword: "x"},
		"password, no impi":  {MSISDN: "15550100102", DigestPassword: "x"},
		"short HA1":          {MSISDN: "15550100102", IMPI: ptr(digestIMPI), DigestHA1: ptr("abc")},
	} {
		if _, err := s.createIMSSubscriber(ctx, &IMSSubscriberCreateInput{Body: sub}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
