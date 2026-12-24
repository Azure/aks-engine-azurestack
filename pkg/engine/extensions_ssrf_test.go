// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package engine

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jarcoal/httpmock"
)

func TestGetExtensionResourceSSRF(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++ }))
	defer server.Close()
	if _, err := getExtensionResource(server.URL+"/metadata/instance#", "ext", "v1", "template-link.json", ""); err == nil {
		t.Error("expected an error requesting an extension from a loopback address")
	}
	if hits != 0 {
		t.Errorf("expected no requests to the loopback server, got %d", hits)
	}

	httpmock.Activate()
	defer httpmock.DeactivateAndReset()
	unexpected := ""
	httpmock.RegisterNoResponder(func(req *http.Request) (*http.Response, error) {
		unexpected = req.URL.String()
		return httpmock.NewStringResponse(http.StatusOK, "[]"), nil
	})
	const root = "https://extensions.contoso.com/"
	httpmock.RegisterResponder("GET", root+"extensions/ext/v1/file.json?sig=a%2Fb", httpmock.NewStringResponder(http.StatusOK, "content"))
	httpmock.RegisterResponder("GET", root+"extensions/redirect/v1/file.json", func(*http.Request) (*http.Response, error) {
		res := httpmock.NewStringResponse(http.StatusFound, "")
		res.Header.Set("Location", "http://169.254.169.254/metadata/instance")
		return res, nil
	})

	b, err := getExtensionResource(root, "ext", "v1", "file.json", "sig=a%2Fb")
	if err != nil || string(b) != "content" {
		t.Errorf("unexpected result requesting a valid extension: %q, %v", b, err)
	}
	for _, c := range []struct{ root, name, version string }{
		{root, "redirect", "v1"},
		{root + "override?", "ext", "v1"},
		{root, "../internal", "v1"},
		{root, "ext", "../../other"},
	} {
		if _, err := getExtensionResource(c.root, c.name, c.version, "file.json", ""); err == nil {
			t.Errorf("expected an error requesting extension %+v", c)
		}
	}
	if unexpected != "" {
		t.Errorf("unexpected request to %s", unexpected)
	}
}
