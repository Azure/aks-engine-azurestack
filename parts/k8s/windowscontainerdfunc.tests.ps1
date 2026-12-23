Describe 'Get-ContainerdMajorVersion' {
    BeforeAll { . $PSScriptRoot\windowscontainerdfunc.ps1 }

    It "'<Output>' should return <Expected>" -TestCases @(
        @{ Output = 'containerd github.com/containerd/containerd 1.6.36-1 88c3d9bc5b5a193f40b7c14fa996d23532d6f956'; Expected = 1 }
        @{ Output = 'containerd github.com/containerd/containerd/v2 v2.0.4+azure 1a43cb6a1035441f9aca8f5666a9b3ef9e70ab20'; Expected = 2 }
    ){
        param ($Output, $Expected)
        Get-ContainerdMajorVersion -VersionOutput $Output | Should -Be $Expected
    }

    It 'should fail when the version is unknown' {
        { Get-ContainerdMajorVersion -VersionOutput 'containerd' } | Should -Throw
    }
}

Describe 'New-ContainerdConfig' {
    BeforeAll { . $PSScriptRoot\windowscontainerdfunc.ps1 }

    It 'containerd <Major> should use its own CRI plugin tables' -TestCases @(
        @{ Major = 1; Build = '17763'; Pause = 'pause:3.8-windows-1809-amd64'; Cni = '[plugins.cri.cni]'; Hyperv = '[plugins.cri.containerd.runtimes.runhcs-wcow-hypervisor-17763]' }
        @{ Major = 2; Build = '26100'; Pause = 'pause:3.8-windows-ltsc2025-amd64'; Cni = "[plugins.'io.containerd.cri.v1.runtime'.cni]"; Hyperv = "[plugins.'io.containerd.cri.v1.runtime'.containerd.runtimes.runhcs-wcow-hypervisor-26100]" }
    ){
        param ($Major, $Build, $Pause, $Cni, $Hyperv)
        $params = @{
            ContainerdMajorVersion = $Major
            TemplateDir            = $PSScriptRoot
            PauseImage             = 'pause:3.8'
            CNIBinDir              = 'c:\k\azurecni\bin'
            CNIConfDir             = 'c:\k\azurecni\netconf'
            WindowsVersion         = Select-Windows-Version -buildNumber $Build
        }

        $config = New-ContainerdConfig @params -SandboxIsolation 0
        $config.Contains($Cni) | Should -Be $true
        $config.Contains($Pause) | Should -Be $true
        $config.Contains('c:/k/azurecni/bin') | Should -Be $true
        $config.Contains('{{') | Should -Be $false
        $config.Contains('hypervisor') | Should -Be $false

        $config = New-ContainerdConfig @params -SandboxIsolation 1 -HypervHandlers @($Build)
        $config.Contains($Hyperv) | Should -Be $true
        $config.Contains('{{') | Should -Be $false
    }
}
