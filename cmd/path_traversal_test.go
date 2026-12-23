// Copyright (c) Microsoft Corporation. All rights reserved.
// Licensed under the MIT license.

package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Azure/aks-engine-azurestack/pkg/api"
	"github.com/Azure/aks-engine-azurestack/pkg/armhelpers"
	. "github.com/onsi/gomega"
)

func TestGenerateRejectsPathTraversal(t *testing.T) {
	model := getAPIModel(ExampleAPIModelWithDNSPrefix, false, "clientID", "clientSecret")

	cases := []struct {
		name, old, new, expectedErr string
		deriveOutputDir             bool
	}{
		{
			name:        "location",
			old:         `"apiVersion": "vlabs",`,
			new:         `"apiVersion": "vlabs", "location": "/../../../outside",`,
			expectedErr: "location",
		},
		{
			name:        "adminUsername",
			old:         `"linuxProfile": { "adminUsername": "azureuser"`,
			new:         `"linuxProfile": { "adminUsername": "../outside"`,
			expectedErr: "adminUsername",
		},
		{
			name:            "dnsPrefix",
			old:             `"dnsPrefix": "mytestcluster"`,
			new:             `"dnsPrefix": "../../outside"`,
			expectedErr:     "DNSPrefix",
			deriveOutputDir: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := NewGomegaWithT(t)
			g.Expect(model).To(ContainSubstring(c.old))
			root := t.TempDir()
			modelPath := filepath.Join(root, "apimodel.json")
			g.Expect(os.WriteFile(modelPath, []byte(strings.Replace(model, c.old, c.new, 1)), 0600)).To(Succeed())

			gc := &generateCmd{apimodelPath: modelPath}
			if !c.deriveOutputDir {
				gc.outputDirectory = filepath.Join(root, "out")
			}
			g.Expect(gc.loadAPIModel()).To(MatchError(ContainSubstring(c.expectedErr)))
		})
	}
}

func TestDeployAutofillRejectsPathTraversal(t *testing.T) {
	newDeployCmd := func(t *testing.T) *deployCmd {
		apiloader := &api.Apiloader{}
		cs, ver, err := apiloader.DeserializeContainerService([]byte(getAPIModel(ExampleAPIModelWithDNSPrefix, false, "clientID", "clientSecret")), false, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		cs.Location = "westus"
		// autofillApimodel only generates an SSH key pair if there is no public key
		cs.Properties.LinuxProfile.SSH.PublicKeys = nil
		return &deployCmd{
			location:         "westus",
			containerService: cs,
			apiVersion:       ver,
			client:           &armhelpers.MockAKSEngineClient{},
			authProvider:     &mockAuthProvider{authArgs: &authArgs{}},
		}
	}

	t.Run("adminUsername", func(t *testing.T) {
		g := NewGomegaWithT(t)
		root := t.TempDir()
		key := filepath.Join(root, "id_rsa")
		g.Expect(os.WriteFile(key, []byte("sentinel"), 0600)).To(Succeed())

		dc := newDeployCmd(t)
		dc.outputDirectory = filepath.Join(root, "out")
		dc.containerService.Properties.LinuxProfile.AdminUsername = "../id"
		g.Expect(autofillApimodel(dc)).To(MatchError(ContainSubstring("adminUsername")))
		g.Expect(os.ReadFile(key)).To(Equal([]byte("sentinel")))
		g.Expect(dc.outputDirectory).ToNot(BeADirectory())
	})

	t.Run("dnsPrefix", func(t *testing.T) {
		g := NewGomegaWithT(t)
		root := t.TempDir()
		work := filepath.Join(root, "a", "b")
		g.Expect(os.MkdirAll(work, 0700)).To(Succeed())
		t.Chdir(work)

		dc := newDeployCmd(t)
		dc.containerService.Properties.MasterProfile.DNSPrefix = "../../escaped"
		g.Expect(autofillApimodel(dc)).To(MatchError(ContainSubstring("DNSPrefix")))
		g.Expect(filepath.Join(root, "a", "escaped")).ToNot(BeADirectory())
	})
}

func TestRotateCertsValidateDeploymentDirectory(t *testing.T) {
	t.Parallel()
	g := NewGomegaWithT(t)
	root := t.TempDir()
	dir := filepath.Join(root, "cluster")
	rcc := &rotateCertsCmd{
		apiModelPath:    filepath.Join(dir, "apimodel.json"),
		backupDirectory: filepath.Join(dir, "_rotate_certs_backup"),
	}
	for _, d := range []string{dir, rcc.backupDirectory} {
		g.Expect(os.MkdirAll(filepath.Join(d, "kubeconfig"), 0700)).To(Succeed())
		for _, f := range []string{"apimodel.json", "ca.key", filepath.Join("kubeconfig", "kubeconfig.local.json")} {
			g.Expect(os.WriteFile(filepath.Join(d, f), nil, 0600)).To(Succeed())
		}
	}
	g.Expect(rcc.validateDeploymentDirectory()).To(Succeed())

	kubeconfig := filepath.Join(dir, "kubeconfig", "kubeconfig.local.json")
	g.Expect(os.Remove(kubeconfig)).To(Succeed())
	if err := os.Symlink(filepath.Join(root, "outside"), kubeconfig); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symbolic links are not available: %s", err)
		}
		t.Fatal(err)
	}
	g.Expect(rcc.validateDeploymentDirectory()).To(MatchError(ContainSubstring("symbolic link")))
}
