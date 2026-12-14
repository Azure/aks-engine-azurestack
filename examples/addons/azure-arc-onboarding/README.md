# Azure Arc enabled Kubernetes

The `azure-arc-onboarding` addon has been removed. Its onboarding container image
is deprecated and its registry is being retired. AKS Engine no longer deploys
the onboarding job.

To connect a cluster to Azure Arc, follow the
[Azure CLI onboarding instructions](https://learn.microsoft.com/azure/azure-arc/kubernetes/quickstart-connect-cluster)
after deploying the cluster. Review the prerequisites and supported environments
in that guide before connecting.

## Migrate an existing configuration

Remove the `azure-arc-onboarding` entry from
`properties.orchestratorProfile.kubernetesConfig.addons` in your cluster API
model before generating, deploying, scaling, or upgrading with this version.
An enabled entry causes validation to fail with migration guidance.

Removing the addon from the API model does not clean up resources that were
deployed by earlier AKS Engine versions. On existing clusters:

1. Remove `/etc/kubernetes/addons/arc-onboarding.yaml` from every control plane
   node. Otherwise, `addon-manager` can recreate the onboarding resources.
2. Delete the onboarding namespace and its job, secret, and service account:

   ```bash
   kubectl delete namespace azure-arc-onboarding --ignore-not-found
   ```

3. Delete the onboarding job's cluster-scoped role binding:

   ```bash
   kubectl delete clusterrolebinding azure-arc-onboarding --ignore-not-found
   ```

The onboarding resources are separate from the Azure Arc agents in the
`azure-arc` namespace. This cleanup does not disconnect an already connected
cluster or remove its agents. For clusters that are already connected, do not
repeat onboarding; manage their agents using Azure Arc tooling.
