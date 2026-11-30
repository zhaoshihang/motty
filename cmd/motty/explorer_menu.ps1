$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$root = $env:MOTTY_MENU_ROOT
$menu = Join-Path $root ($env:MOTTY_MENU_BASE + '.explorer')
$layout = Join-Path $menu 'AppxManifest.xml'
$action = $env:MOTTY_MENU_ACTION
$install = $action -eq 'register'
$devMode = Get-ItemPropertyValue 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\AppModelUnlock' -Name AllowDevelopmentWithoutDevLicense -ErrorAction SilentlyContinue

if ($action -eq 'status') {
    $registered = $false
    $manager = [Windows.Management.Deployment.PackageManager,Windows.Management.Deployment,ContentType=WindowsRuntime]::new()
    foreach ($pkg in Get-AppxPackage -Name $env:MOTTY_MENU_ID) {
        $external = $manager.FindPackageForUser('', $pkg.PackageFullName).EffectiveExternalPath
        if ($external -eq $root -and $pkg.Status -eq 'Ok') {
            $registered = $true
            break
        }
    }
    if ($registered) {
        Write-Output 'registered'
    }
    $cer = Join-Path $menu 'Publisher.cer'
    if (!($env:MOTTY_MENU_BASE -eq 'motty-dev' -and $devMode -eq 1) -and (Test-Path -LiteralPath $cer -PathType Leaf)) {
        $thumb = ([Security.Cryptography.X509Certificates.X509Certificate2]::new($cer)).Thumbprint
        $trusted = (Test-Path "Cert:\LocalMachine\TrustedPeople\$thumb") -or (Test-Path "Cert:\LocalMachine\Root\$thumb")
        if (!$trusted) {
            Write-Output 'cert-untrusted'
        }
    }
    return
}

if ($install) {
    $identity = ([xml][IO.File]::ReadAllText($layout)).Package.Identity
}

$manager = [Windows.Management.Deployment.PackageManager,Windows.Management.Deployment,ContentType=WindowsRuntime]::new()
foreach ($pkg in Get-AppxPackage -Name $env:MOTTY_MENU_ID) {
    $external = $manager.FindPackageForUser('', $pkg.PackageFullName).EffectiveExternalPath
    if ($external -ne $root) {
        if ($install -or !$external -or !(Test-Path -LiteralPath $external -PathType Container)) {
            Remove-AppxPackage -Package $pkg.PackageFullName
        }
        continue
    }
    if (!$install) {
        Remove-AppxPackage -Package $pkg.PackageFullName
    } elseif ($pkg.Status -eq 'Ok' -and $pkg.Version -eq $identity.Version -and
              $pkg.Publisher -eq $identity.Publisher -and $pkg.Architecture -eq $identity.ProcessorArchitecture) {
        # Explorer may be using the DLL. An already registered build needs no deployment.
        return
    }
}
if (!$install) { return }

if ($env:MOTTY_MENU_BASE -eq 'motty-dev' -and $devMode -eq 1) {
    Add-AppxPackage -Register -Path $layout -ExternalLocation $root
} else {
    Add-AppxPackage -Path (Join-Path $menu 'MottyExplorer.msix') -ExternalLocation $root
}
if (!(Get-AppxPackage -Name $env:MOTTY_MENU_ID)) { throw 'Explorer package registration was not found.' }
