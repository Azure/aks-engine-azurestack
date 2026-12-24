// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package vlabs

import (
	"strings"
	"testing"
)

// TestValidateURLForSSRF_DangerousHostnames tests SSRF protection
func TestValidateURLForSSRF_DangerousHostnames(t *testing.T) {
	dangerousURLs := []string{
		"https://localHoSt/",
		"https://127.0.1.2/",
		"https://0177.0.23.19/", // Octal representation
		"https://2130706433/",   // Decimal representation
		"https://0x7f.00331.0246.174/",
		"https://[::1]/",
		"https://[fc00::]/",
		"https://169.254.169.254/", // AWS/Azure metadata service
		"http://localhost/test",
		"http://127.0.0.1/api",
		"http://0.0.0.0/",
		"https://[0:0:0:0:0:0:0:1]/",
	}

	for _, url := range dangerousURLs {
		t.Run(url, func(t *testing.T) {
			err := validateURLForSSRF(url)
			if err == nil {
				t.Errorf("Expected validation to fail for dangerous URL: %s", url)
			}
		})
	}
}

// TestValidateURLForSSRF_SafeHostnames tests legitimate URLs are allowed
func TestValidateURLForSSRF_SafeHostnames(t *testing.T) {
	safeURLs := []string{
		"https://vault.azure.net/",
		"https://example.com/path",
		"https://subdomain.example.com/",
		"https://management.azure.com/",
	}

	for _, url := range safeURLs {
		t.Run(url, func(t *testing.T) {
			err := validateURLForSSRF(url)
			if err != nil {
				t.Errorf("Expected validation to pass for safe URL: %s, got error: %v", url, err)
			}
		})
	}
}

// TestContainsPathTraversal_DangerousPaths tests path traversal detection
func TestContainsPathTraversal_DangerousPaths(t *testing.T) {
	dangerousPaths := []string{
		"/../../OtherPath/",
		"/..//OtherPath/",
		"/%2E%2E%2f/OtherPath/",
		"../../../etc/passwd",
		"..\\..\\..\\windows\\system32",
		"%2e%2e%2ftest",
		"%2E%2E%2Ftest",
		"%252e%252e%252ftest",
		"..%2ftest",
		"..%5ctest",
	}

	for _, path := range dangerousPaths {
		t.Run(path, func(t *testing.T) {
			result := containsPathTraversal(path)
			if !result {
				t.Errorf("Expected path traversal detection to return true for: %s", path)
			}
		})
	}
}

// TestContainsPathTraversal_SafePaths tests legitimate paths are allowed
func TestContainsPathTraversal_SafePaths(t *testing.T) {
	safePaths := []string{
		"/subscriptions/abc123/resourceGroups/myRG",
		"/test/path/to/resource",
		"mySecretName",
		"valid-secret-name-123",
	}

	for _, path := range safePaths {
		t.Run(path, func(t *testing.T) {
			result := containsPathTraversal(path)
			if result {
				t.Errorf("Expected path traversal detection to return false for safe path: %s", path)
			}
		})
	}
}

func TestValidateStringLength(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		fieldName string
		maxLength int
		hasError  bool
	}{
		{
			name:      "Within limit",
			value:     "short",
			fieldName: "TestField",
			maxLength: 10,
			hasError:  false,
		},
		{
			name:      "At limit",
			value:     "exactlyten",
			fieldName: "TestField",
			maxLength: 10,
			hasError:  false,
		},
		{
			name:      "Exceeds limit",
			value:     "this is way too long",
			fieldName: "TestField",
			maxLength: 10,
			hasError:  true,
		},
		{
			name:      "Empty string",
			value:     "",
			fieldName: "TestField",
			maxLength: 10,
			hasError:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateStringLength(tt.value, tt.fieldName, tt.maxLength)
			if tt.hasError && err == nil {
				t.Errorf("Expected error for value length %d with max %d", len(tt.value), tt.maxLength)
			}
			if !tt.hasError && err != nil {
				t.Errorf("Unexpected error: %v", err)
			}
		})
	}
}

func TestValidateKeyVaultSecretsWithSSRF(t *testing.T) {
	tests := []struct {
		name                    string
		secrets                 []KeyVaultSecrets
		requireCertificateStore bool
		expectError             bool
	}{
		{
			name: "Valid KeyVault URL",
			secrets: []KeyVaultSecrets{
				{
					SourceVault: &KeyVaultID{
						ID: "/subscriptions/sub123/resourceGroups/rg1/providers/Microsoft.KeyVault/vaults/myvault",
					},
					VaultCertificates: []KeyVaultCertificate{
						{
							CertificateURL:   "https://myvault.vault.azure.net/secrets/mycert",
							CertificateStore: "My",
						},
					},
				},
			},
			requireCertificateStore: true,
			expectError:             false,
		},
		{
			name: "Dangerous hostname in vault URL",
			secrets: []KeyVaultSecrets{
				{
					SourceVault: &KeyVaultID{
						ID: "/subscriptions/sub123/resourceGroups/rg1/providers/Microsoft.KeyVault/vaults/localhost",
					},
					VaultCertificates: []KeyVaultCertificate{
						{
							CertificateURL:   "https://localhost/secrets/mycert",
							CertificateStore: "My",
						},
					},
				},
			},
			requireCertificateStore: true,
			expectError:             true,
		},
		{
			name: "Path traversal in certificate URL",
			secrets: []KeyVaultSecrets{
				{
					SourceVault: &KeyVaultID{
						ID: "/subscriptions/sub123/resourceGroups/rg1/providers/Microsoft.KeyVault/vaults/myvault",
					},
					VaultCertificates: []KeyVaultCertificate{
						{
							CertificateURL:   "https://vault.azure.net/../../secrets/mycert",
							CertificateStore: "My",
						},
					},
				},
			},
			requireCertificateStore: true,
			expectError:             true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateKeyVaultSecrets(tt.secrets, tt.requireCertificateStore)
			if tt.expectError && err == nil {
				t.Errorf("Expected error but got none")
			}
			if !tt.expectError && err != nil {
				t.Errorf("Unexpected error: %v", err)
			}
		})
	}
}

// TestValidateLocation_PathTraversal tests that locations cannot be used to build arbitrary paths
func TestValidateLocation_PathTraversal(t *testing.T) {
	tests := map[string]bool{
		"westus2":                  true,
		"East US":                  true,
		"local":                    true,
		"my-region":                true,
		"/../../../outside-target": false,
		`\..\outside`:              false,
		"..":                       false,
		"local.contoso":            false,
		"local\n":                  false,
		"local\x00":                false,
		"-local":                   false,
		"c:local":                  false,
	}
	for location, valid := range tests {
		t.Run(location, func(t *testing.T) {
			cs := getK8sDefaultContainerService(false)
			cs.Location = location
			if err := cs.Validate(false); (err == nil) != valid {
				t.Errorf("location %q: expected valid=%t, got error: %v", location, valid, err)
			}
		})
	}
}

// TestValidateLinuxProfile_AdminUsernamePathTraversal tests that usernames cannot be used to build arbitrary paths
func TestValidateLinuxProfile_AdminUsernamePathTraversal(t *testing.T) {
	tests := map[string]bool{
		"azureuser":             true,
		"AzureUser_1":           true,
		"first.last-name":       true,
		"":                      false,
		"../id":                 false,
		"../../../outside/id":   false,
		`..\id`:                 false,
		"/etc/id":               false,
		"..":                    false,
		"-user":                 false,
		"user\n":                false,
		"c:user":                false,
		"user name":             false,
		"user;reboot":           false,
		strings.Repeat("a", 65): false,
	}
	for username, valid := range tests {
		t.Run(username, func(t *testing.T) {
			cs := getK8sDefaultContainerService(false)
			cs.Properties.LinuxProfile.AdminUsername = username
			if err := cs.Validate(false); (err == nil) != valid {
				t.Errorf("adminUsername %q: expected valid=%t, got error: %v", username, valid, err)
			}
		})
	}
}

// TestValidateURLForSSRF_Bypasses tests URLs that are parsed differently by validators and HTTP clients
func TestValidateURLForSSRF_Bypasses(t *testing.T) {
	encodedTraversal := "../"
	for i := 0; i < 15; i++ {
		encodedTraversal = strings.NewReplacer("%", "%25", ".", "%2e", "/", "%2f").Replace(encodedTraversal)
	}
	urls := []string{
		"https://safe.example.com%3f@169.254.169.254/metadata/instance",
		"https://safe.example.com%23@169.254.169.254/metadata/instance",
		"https://safe.example.com%2f@169.254.169.254/metadata/instance",
		"https://myvault.vault.azure.net/secrets/item%23/../../other",
		"https://myvault.vault.azure.net/secrets/item%3f/../../other",
		"https://myvault.vault.azure.net/" + encodedTraversal,
		"https://[::]/",
		"https://[::1%2561]/",
		"https://127.1/",
		"https://169.254.43518/",
		"https://169.254.0xa9.0xfe/",
		"https://169.254.0251.0376/",
		"https://100.64.0.1/",
		"gopher://example.com/",
		"file:///etc/passwd",
		"//169.254.169.254/metadata",
		"https:169.254.169.254/metadata",
	}
	for _, url := range urls {
		t.Run(url, func(t *testing.T) {
			if err := validateURLForSSRF(url); err == nil {
				t.Errorf("Expected validation to fail for URL: %s", url)
			}
		})
	}
}

func TestValidateCustomCloudProfile_SSRF(t *testing.T) {
	tests := []struct {
		name      string
		portalURL string
		env       *Environment
		valid     bool
	}{
		{"portal", "https://portal.local.azurestack.external/", nil, true},
		{"portal without trailing slash", "https://portal.local.azurestack.external", nil, true},
		{"portal user information", "https://portal.local.@127.0.0.1:8443/", nil, false},
		{"portal IMDS", "https://portal.local.@169.254.169.254/", nil, false},
		{"portal localhost", "https://portal.local.localhost/", nil, false},
		{"portal fragment", "https://portal.local.contoso.com/#", nil, false},
		{"portal path", "https://portal.local.contoso.com/path", nil, false},
		{"portal without FQDN", "https://portal.local./", nil, false},
		{
			name:      "azure stack environment",
			portalURL: "https://portal.local.azurestack.external/",
			env: &Environment{
				Name:                    "AzureStackCloud",
				ResourceManagerEndpoint: "https://management.local.azurestack.external/",
				ActiveDirectoryEndpoint: "https://adfs.local.azurestack.external/",
			},
			valid: true,
		},
		{
			name:      "azure stack environment with IMDS resource manager",
			portalURL: "https://portal.local.azurestack.external/",
			env:       &Environment{Name: "AzureStackCloud", ResourceManagerEndpoint: "https://169.254.169.254/"},
		},
		{name: "custom cloud", env: &Environment{Name: "custom", ResourceManagerEndpoint: "https://management.contoso.com"}, valid: true},
		{name: "resource manager IMDS", env: &Environment{Name: "custom", ResourceManagerEndpoint: "http://169.254.169.254/metadata/instance#"}},
		{name: "resource manager over HTTP", env: &Environment{Name: "custom", ResourceManagerEndpoint: "http://management.contoso.com/"}},
		{name: "resource manager query", env: &Environment{Name: "custom", ResourceManagerEndpoint: "https://management.contoso.com/?"}},
		{name: "active directory loopback", env: &Environment{Name: "custom", ActiveDirectoryEndpoint: "https://127.0.0.1/"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := getK8sDefaultContainerService(false)
			cs.Location = "local"
			cs.Properties.CustomCloudProfile = &CustomCloudProfile{PortalURL: tt.portalURL, Environment: tt.env}
			if err := cs.validateCustomCloudProfile(); (err == nil) != tt.valid {
				t.Errorf("expected valid=%t, got error: %v", tt.valid, err)
			}
		})
	}
}

func TestValidateExtensions_SSRF(t *testing.T) {
	const rootURL = "https://raw.githubusercontent.com/Azure/aks-engine/master/"
	tests := []struct {
		name      string
		extension ExtensionProfile
		valid     bool
	}{
		{"default root", ExtensionProfile{Name: "hello-world", Version: "v1"}, true},
		{"custom root", ExtensionProfile{Name: "hello_world", Version: "1.0", RootURL: rootURL, Script: "scripts/hello.sh"}, true},
		{"IMDS root", ExtensionProfile{Name: "ext", Version: "v1", RootURL: "http://169.254.169.254/metadata/instance#"}, false},
		{"internal root", ExtensionProfile{Name: "ext", Version: "v1", RootURL: "https://10.0.0.1/"}, false},
		{"HTTP root", ExtensionProfile{Name: "ext", Version: "v1", RootURL: "http://extensions.contoso.com/"}, false},
		{"root with query", ExtensionProfile{Name: "ext", Version: "v1", RootURL: "https://extensions.contoso.com/override?"}, false},
		{"name traversal", ExtensionProfile{Name: "../internal", Version: "v1"}, false},
		{"version traversal", ExtensionProfile{Name: "ext", Version: "../../other"}, false},
		{"encoded version traversal", ExtensionProfile{Name: "ext", Version: "%2e%2e"}, false},
		{"script traversal", ExtensionProfile{Name: "ext", Version: "v1", Script: "a/../../b.sh"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cs := getK8sDefaultContainerService(false)
			cs.Properties.ExtensionProfiles = []*ExtensionProfile{&tt.extension}
			if err := cs.Properties.validateExtensions(); (err == nil) != tt.valid {
				t.Errorf("expected valid=%t, got error: %v", tt.valid, err)
			}
		})
	}
}
