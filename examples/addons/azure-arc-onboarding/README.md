# Azure Arc enabled Kubernetes

The `azure-arc-onboarding` addon has been removed. Its onboarding container image
is deprecated and its registry is being retired. AKS Engine no longer deploys
the onboarding job.

To connect a cluster to Azure Arc, follow the
[Azure CLI onboarding instructions](https://learn.microsoft.com/azure/azure-arc/kubernetes/quickstart-connect-cluster)
after deploying the cluster. Review the prerequisites and supported environments
in that guide before connecting.

## Remove legacy onboarding resources

Removing the addon from AKS Engine does not clean up previously deployed
resources or disconnect Azure Arc. Follow these steps to clean up the legacy
onboarding resources before disconnecting or switching onboarding methods.

Before deleting resources, record the Azure subscription, resource group, and
connected cluster name used by the addon. Use the original API model or the
Azure portal; these values might differ from the AKS Engine cluster's resource
group and name. Ensure `kubectl` targets the intended cluster:

```bash
kubectl config current-context
```

1. On **every control plane node**, remove the old manifest:

   ```bash
   sudo rm -f /etc/kubernetes/addons/arc-onboarding.yaml
   ```

   Do this before deleting Kubernetes resources. Otherwise, `addon-manager`
   can recreate the namespace, credentials, and onboarding job. If you back up
   the manifest, keep the backup outside `/etc/kubernetes/addons` and protect it
   because it contains credentials.

2. Delete the onboarding namespace and its job, secret, and service account:

   ```bash
   kubectl delete namespace azure-arc-onboarding --ignore-not-found
   ```

3. Delete the onboarding job's cluster-scoped role binding:

   ```bash
   kubectl delete clusterrolebinding azure-arc-onboarding --ignore-not-found
   ```

   Do not delete the built-in `cluster-admin` ClusterRole that the binding used.

This removes the legacy onboarding job, not the Azure Arc agents in the
`azure-arc` namespace. An already connected cluster remains connected until
you explicitly disconnect it.

## Disconnect Azure Arc

Disconnecting deletes the Azure Arc connected-cluster resource, associated
configuration resources, and agents on the cluster. Review any Azure Arc
extensions, GitOps configurations, and services that depend on the connection
before proceeding. This step is not required merely to remove the retired
onboarding addon.

Use an identity with permission to delete the connected-cluster resource and
administrator access to the Kubernetes cluster. With the Azure CLI
`connectedk8s` extension installed or updated, select the recorded subscription
and disconnect using the recorded resource group and connected cluster name:

```azurecli
az account set --subscription "<subscription-id>"
az connectedk8s delete --name "<connected-cluster-name>" --resource-group "<arc-resource-group>"
```

Keep the kubeconfig context pointing to the cluster during this operation so
the command can remove its agents. Deleting only the Azure resource in the
portal leaves agents running on the cluster. Do not delete the `azure-arc`
namespace as a substitute for the supported disconnect command.

Confirm that the connected-cluster resource is gone and that no Azure Arc
agent deployments or pods remain:

```azurecli
az connectedk8s show --name "<connected-cluster-name>" --resource-group "<arc-resource-group>"
```

```bash
kubectl get deployments,pods -n azure-arc
```

The first command should report that the resource was not found; the second
should list no agent deployments or pods. If deletion fails or agents remain,
resolve the failure using the
[Azure Arc cleanup guidance](https://learn.microsoft.com/azure/azure-arc/kubernetes/quickstart-connect-cluster#clean-up-resources)
before reconnecting.

Do not delete a shared resource group or service principal as part of this
cleanup. Remove dedicated credentials or role assignments only after confirming
that no other workload uses them.

## Reconnect using a supported method

After cleanup succeeds, follow the current
[Azure Arc onboarding instructions](https://learn.microsoft.com/azure/azure-arc/kubernetes/quickstart-connect-cluster)
to connect using Azure CLI or Azure PowerShell. Verify the supported environment,
permissions, and network prerequisites, then verify the connection and agent
health as described in that guide. Do not restore the retired addon or its
manifest.
