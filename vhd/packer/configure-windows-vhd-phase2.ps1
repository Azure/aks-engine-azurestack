<#
    .SYNOPSIS
        Used to produce Windows AKS images.

    .DESCRIPTION
        This script is used by packer to produce Windows AKS images.
#>

param()

$ErrorActionPreference = "Stop"

filter Timestamp { "$(Get-Date -Format o): $_" }

$windowsBuild = (Get-ItemProperty "HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion").CurrentBuild
switch ($windowsBuild) {
    "17763" {
        $global:containerdPackageUrl = "https://mobyartifacts.azureedge.net/moby/moby-containerd/1.6.36+azure/windows/windows_amd64/moby-containerd-1.6.36+azure-u1.amd64.zip"
        $global:osContainerImages = @(
            "mcr.microsoft.com/windows/servercore:ltsc2019",
            "mcr.microsoft.com/windows/nanoserver:1809",
            "mcr.microsoft.com/oss/kubernetes/pause:3.8")
    }
    "26100" {
        # Windows Server 2025 can also run Windows Server 2022 containers
        $global:containerdPackageUrl = "https://packages.aks.azure.com/containerd/windows/v2.0.4-azure.1/binaries/containerd-v2.0.4-azure.1-windows-amd64.tar.gz"
        $global:osContainerImages = @(
            "mcr.microsoft.com/windows/servercore:ltsc2025",
            "mcr.microsoft.com/windows/servercore:ltsc2022",
            "mcr.microsoft.com/windows/nanoserver:ltsc2025",
            "mcr.microsoft.com/windows/nanoserver:ltsc2022",
            "mcr.microsoft.com/oss/v2/kubernetes/pause:3.10.1")
    }
    default { throw "Windows build '$windowsBuild' is not supported" }
}

function Write-Log($Message) {
    $msg = $message | Timestamp
    Write-Output $msg
}
function Get-ContainerImages {
    $containerdImagePullNotesFilePath = "c:\containerd-image-pull-notes.txt"
    $imagesToPull = $global:osContainerImages + @(
        "mcr.microsoft.com/oss/v2/kubernetes/azure-cloud-node-manager:v1.33.1",
        "mcr.microsoft.com/oss/v2/kubernetes/azure-cloud-node-manager:v1.34.8",
        "mcr.microsoft.com/oss/v2/kubernetes/azure-cloud-node-manager:v1.35.4",
        "mcr.microsoft.com/oss/v2/kubernetes-csi/azuredisk-csi:v1.33.7-windows-hp",
        "mcr.microsoft.com/oss/v2/kubernetes-csi/azuredisk-csi:v1.34.3-windows-hp",
        "mcr.microsoft.com/oss/v2/kubernetes-csi/csi-node-driver-registrar:v2.15.0",
        "mcr.microsoft.com/oss/v2/kubernetes-csi/csi-node-driver-registrar:v2.16.0",
        "mcr.microsoft.com/oss/v2/kubernetes-csi/livenessprobe:v2.17.0",
        "mcr.microsoft.com/oss/v2/kubernetes-csi/livenessprobe:v2.18.0",
        "mcr.microsoft.com/oss/kubernetes/windows-host-process-containers-base-image:v1.0.0")

    # start containerd to pre-pull the images to disk on VHD
    # CSE will configure and register containerd as a service at deployment time
    Start-Job -Name containerd -ScriptBlock { containerd.exe }
    foreach ($image in $imagesToPull) {
        & ctr.exe -n k8s.io images pull $image > $containerdImagePullNotesFilePath
    }
    Write-Log "Begin listing containerd images"
    $imagesList = & ctr.exe -n k8s.io images list
    foreach ($line in $imagesList) {
        Write-Output $line
    }
    Write-Log "End listing containerd images"
    Stop-Job  -Name containerd
    Remove-Job -Name containerd
}

function Get-FilesToCacheOnVHD {
    Write-Log "Caching misc files on VHD"

    $map = @{
        "c:\akse-cache\"              = @(
            "https://github.com/Azure/aks-engine-azurestack/raw/master/scripts/collect-windows-logs.ps1",
            "https://github.com/Microsoft/SDN/raw/master/Kubernetes/flannel/l2bridge/cni/win-bridge.exe",
            "https://github.com/microsoft/SDN/raw/master/Kubernetes/windows/debug/collectlogs.ps1",
            "https://github.com/microsoft/SDN/raw/master/Kubernetes/windows/debug/dumpVfpPolicies.ps1",
            "https://github.com/microsoft/SDN/raw/master/Kubernetes/windows/debug/portReservationTest.ps1",
            "https://github.com/microsoft/SDN/raw/master/Kubernetes/windows/debug/starthnstrace.cmd",
            "https://github.com/microsoft/SDN/raw/master/Kubernetes/windows/debug/startpacketcapture.cmd",
            "https://github.com/microsoft/SDN/raw/master/Kubernetes/windows/debug/stoppacketcapture.cmd",
            "https://github.com/Microsoft/SDN/raw/master/Kubernetes/windows/debug/VFP.psm1",
            "https://github.com/microsoft/SDN/raw/master/Kubernetes/windows/helper.psm1",
            "https://github.com/microsoft/SDN/raw/master/Kubernetes/windows/hns.v2.psm1"
        );
        "c:\akse-cache\containerd\"   = @(
            $global:containerdPackageUrl
        );
        "c:\akse-cache\csi-proxy\"    = @(
            "https://packages.aks.azure.com/csi-proxy/v1.1.3/binaries/csi-proxy-v1.1.3.tar.gz"
        );
        "c:\akse-cache\win-k8s\"      = @(
            "https://packages.aks.azure.com/kubernetes/v1.33.10/windowszip/v1.33.10-1int.zip"
            "https://packages.aks.azure.com/kubernetes/v1.34.4/windowszip/v1.34.4-1int.zip"
            "https://packages.aks.azure.com/kubernetes/v1.35.0/windowszip/v1.35.0-1int.zip"
        );
        "c:\akse-cache\win-vnet-cni\" = @(
            "https://packages.aks.azure.com/azure-cni/v1.4.59/binaries/azure-vnet-cni-windows-amd64-v1.4.59.zip"
        )
    }

    foreach ($dir in $map.Keys) {
        New-Item -ItemType Directory $dir -Force | Out-Null

        foreach ($URL in $map[$dir]) {
            $fileName = [IO.Path]::GetFileName($URL)
            $dest = [IO.Path]::Combine($dir, $fileName)

            Write-Log "Downloading $URL to $dest"
            curl.exe -f --retry 5 --retry-delay 0 -L $URL -o $dest
            if ($LASTEXITCODE) {
                throw "Curl exited with '$LASTEXITCODE' while attemping to downlaod '$URL'"
            }
        }
    }

    $acrCredentialProviderUrls = @(
        @{ Url = "https://github.com/kubernetes-sigs/cloud-provider-azure/releases/download/v1.33.1/azure-acr-credential-provider-windows-amd64.exe"; K8sVersion = "v1.33" },
        @{ Url = "https://github.com/kubernetes-sigs/cloud-provider-azure/releases/download/v1.34.8/azure-acr-credential-provider-windows-amd64.exe"; K8sVersion = "v1.34" },
        @{ Url = "https://github.com/kubernetes-sigs/cloud-provider-azure/releases/download/v1.35.4/azure-acr-credential-provider-windows-amd64.exe"; K8sVersion = "v1.35" }
    )

    $credentialProviderDir = "c:\k\credential-provider\"
    New-Item -ItemType Directory $credentialProviderDir -Force | Out-Null
    
    foreach ($providerInfo in $acrCredentialProviderUrls) {
        $versionedFileName = "azure-acr-credential-provider-windows-amd64-$($providerInfo.K8sVersion).exe"
        $dest = [IO.Path]::Combine($credentialProviderDir, $versionedFileName)

        curl.exe -f --retry 5 --retry-delay 0 -L $providerInfo.Url -o $dest
        if ($LASTEXITCODE) {
            throw "Curl exited with '$LASTEXITCODE' while attempting to download '$($providerInfo.Url)'"
        }
    }
}

function Install-ContainerD {
    Write-Log "Getting containerD binaries from $global:containerdPackageUrl"

    $installDir = "c:\program files\containerd"
    Write-Log "Installing containerd to $installDir"
    New-Item -ItemType Directory $installDir -Force | Out-Null

    if ($global:containerdPackageUrl.endswith(".zip")) {
        $zipPath = [IO.Path]::Combine($installDir, "containerd.zip")
        Invoke-WebRequest -UseBasicParsing -Uri $global:containerdPackageUrl -OutFile $zipPath
        Expand-Archive -path $zipPath -DestinationPath $installDir -Force
        Remove-Item -Path $zipPath | Out-Null
    } else {
        $tarPath = [IO.Path]::Combine($installDir, "containerd.tar.gz")
        Invoke-WebRequest -UseBasicParsing -Uri $global:containerdPackageUrl -OutFile $tarPath
        tar -xzf $tarPath --strip=1 -C $installDir
        Remove-Item -Path $tarPath | Out-Null
    }

    $newPath = [Environment]::GetEnvironmentVariable("Path", [EnvironmentVariableTarget]::Machine) + ";$installDir"
    [Environment]::SetEnvironmentVariable("Path", $newPath, [EnvironmentVariableTarget]::Machine)
    $env:Path += ";$installDir"
}

function Set-WinRmServiceAutoStart {
    Write-Log "Setting WinRM service start to auto"
    sc.exe config winrm start=auto
}

function Update-Registry {
    # These fixes only apply to Windows Server 2019
    if ($windowsBuild -eq "17763") {
        # Enable HNS fixed gated behind reg keys for Windows Server 2019
        Write-Log "Enable a HNS fix (0x40) in 2022-11B and another HNS fix (0x10)"
        $hnsControlFlag=0x50
        $currentValue=(Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\hns\State" -Name HNSControlFlag -ErrorAction Ignore)
        if (![string]::IsNullOrEmpty($currentValue)) {
            Write-Log "The current value of HNSControlFlag is $currentValue"
            $hnsControlFlag=([int]$currentValue.HNSControlFlag -bor $hnsControlFlag)
        }
        Set-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\hns\State" -Name HNSControlFlag -Value $hnsControlFlag -Type DWORD

        # --- WCIFS Fix ---
        Write-Log "Enable a WCIFS fix in 2022-10B"
        $currentValue=(Get-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\wcifs" -Name WcifsSOPCountDisabled -ErrorAction Ignore)
        if (![string]::IsNullOrEmpty($currentValue)) {
            Write-Log "The current value of WcifsSOPCountDisabled is $currentValue"
        }
        Set-ItemProperty -Path "HKLM:\SYSTEM\CurrentControlSet\Services\wcifs" -Name WcifsSOPCountDisabled -Value 0 -Type DWORD
    }

    # --- TLS 1.0 and 1.1 Disablement ---
    Write-Host "Disabling TLS 1.0 and 1.1 for Client and Server roles"
    $basePath = "HKLM:\SYSTEM\CurrentControlSet\Control\SecurityProviders\SCHANNEL\Protocols"
    $protocols = @(
        @{ Name = "TLS 1.0"; Roles = @("Client", "Server") },
        @{ Name = "TLS 1.1"; Roles = @("Client", "Server") }
    )
    foreach ($protocol in $protocols) {
        foreach ($role in $protocol.Roles) {
            $regPath = Join-Path -Path $basePath -ChildPath "$($protocol.Name)\$role"
            if (-not (Test-Path $regPath)) {
                New-Item -Path $regPath -Force | Out-Null
            }
            New-ItemProperty -Path $regPath -Name "Enabled" -Value 0 -PropertyType "DWORD" -Force
            New-ItemProperty -Path $regPath -Name "DisabledByDefault" -Value 1 -PropertyType "DWORD" -Force
        }
    }
    Write-Host "TLS 1.0 and 1.1 have been disabled successfully."
}

# Disable progress writers for this session to greatly speed up operations such as Invoke-WebRequest
$ProgressPreference = 'SilentlyContinue'

Write-Log "Performing actions for provisioning phase 2 for container runtime 'containerd'"
Set-WinRmServiceAutoStart
Install-ContainerD
Update-Registry
Get-ContainerImages
Get-FilesToCacheOnVHD
(New-Guid).Guid | Out-File -FilePath 'c:\vhd-id.txt'