// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jarcoal/httpmock"
)

func TestSetCustomCloudProfileEnvironmentSSRF(t *testing.T) {
	hits := 0
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++ })
	server := httptest.NewServer(handler)
	defer server.Close()

	customCloud := func(endpoint string) *CustomCloudProfile {
		return &CustomCloudProfile{Environment: &Environment{Name: "custom", ResourceManagerEndpoint: endpoint}}
	}
	for name, profile := range map[string]*CustomCloudProfile{
		"portal user information":   {PortalURL: "https://portal.local.@" + strings.TrimPrefix(server.URL, "http://") + "/"},
		"portal localhost":          {PortalURL: "https://portal.local.localhost/"},
		"resource manager loopback": customCloud(server.URL + "/metadata/instance#"),
	} {
		t.Run(name, func(t *testing.T) {
			cs := ContainerService{Location: "local", Properties: &Properties{CustomCloudProfile: profile}}
			err := cs.SetCustomCloudProfileEnvironment()
			if err == nil || strings.Contains(err.Error(), "failed to retrieve") {
				t.Errorf("expected the URL to be rejected before it is requested, got error: %v", err)
			}
		})
	}
	if hits != 0 {
		t.Errorf("expected no requests to the loopback server, got %d", hits)
	}

	t.Run("redirect", func(t *testing.T) {
		httpmock.Activate()
		defer httpmock.DeactivateAndReset()
		httpmock.RegisterResponder("GET", "https://management.local.contoso.com/metadata/endpoints?api-version=1.0", func(*http.Request) (*http.Response, error) {
			res := httpmock.NewStringResponse(http.StatusFound, "")
			res.Header.Set("Location", "http://169.254.169.254/metadata/instance")
			return res, nil
		})
		imds := 0
		httpmock.RegisterResponder("GET", "http://169.254.169.254/metadata/instance", func(*http.Request) (*http.Response, error) {
			imds++
			return httpmock.NewStringResponse(http.StatusOK, "{}"), nil
		})
		cs := ContainerService{Location: "local", Properties: &Properties{CustomCloudProfile: &CustomCloudProfile{PortalURL: "https://portal.local.contoso.com/"}}}
		if err := cs.SetCustomCloudProfileEnvironment(); err == nil {
			t.Error("expected an error following a redirect to the metadata service")
		}
		if imds != 0 {
			t.Error("expected no requests to the metadata service")
		}
	})
}
