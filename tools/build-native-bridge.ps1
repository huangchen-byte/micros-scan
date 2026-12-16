param(
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    [string]$OpenCVVersion = "4.9.0",
    [string]$CacheRoot = "",
    [string]$OutDir = ""
)

$ErrorActionPreference = "Stop"

$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if ([string]::IsNullOrWhiteSpace($CacheRoot)) {
    $CacheRoot = Join-Path $RepoRoot "build\native-cache\windows-$Arch"
}
if ([string]::IsNullOrWhiteSpace($OutDir)) {
    $OutDir = Join-Path $RepoRoot "internal\recognizer\wechat\prebuilt\windows_$Arch"
}

$OpenCVInstall = Join-Path $CacheRoot "opencv-install"
$OpenCVSrcRoot = Join-Path $CacheRoot "src"
$OpenCVDir = Join-Path $OpenCVSrcRoot "opencv-$OpenCVVersion"
$ContribDir = Join-Path $OpenCVSrcRoot "opencv_contrib-$OpenCVVersion"
$OpenCVBuild = Join-Path $CacheRoot "opencv-build"
$BridgeBuild = Join-Path $CacheRoot "bridge-build"

$CmakeArch = if ($Arch -eq "arm64") { "ARM64" } else { "x64" }

New-Item -ItemType Directory -Force -Path $OpenCVSrcRoot, $OpenCVBuild, $BridgeBuild, $OutDir | Out-Null

$OpenCVConfig = Join-Path $OpenCVInstall "OpenCVConfig.cmake"
if (-not (Test-Path $OpenCVConfig)) {
    $OpenCVConfigAlt = Join-Path $OpenCVInstall "x64\vc17\staticlib\OpenCVConfig.cmake"
}

if (-not (Get-ChildItem -Path $OpenCVInstall -Filter "OpenCVConfig.cmake" -Recurse -ErrorAction SilentlyContinue)) {
    if (-not (Test-Path $OpenCVDir)) {
        Write-Host "== Cloning OpenCV $OpenCVVersion..."
        git clone --depth 1 --branch $OpenCVVersion https://github.com/opencv/opencv.git $OpenCVDir
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }
    if (-not (Test-Path $ContribDir)) {
        Write-Host "== Cloning opencv_contrib $OpenCVVersion..."
        git clone --depth 1 --branch $OpenCVVersion https://github.com/opencv/opencv_contrib.git $ContribDir
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }

    Write-Host "== Configuring minimal static OpenCV ($CmakeArch)..."
    $OpenCVCMakeArgs = @(
        "-S", $OpenCVDir,
        "-B", $OpenCVBuild,
        "-A", $CmakeArch,
        "-DCMAKE_BUILD_TYPE=Release",
        "-DCMAKE_INSTALL_PREFIX=$OpenCVInstall",
        "-DBUILD_SHARED_LIBS=OFF",
        "-DBUILD_WITH_STATIC_CRT=ON",
        "-DOPENCV_EXTRA_MODULES_PATH=$($ContribDir)\modules",
        "-DBUILD_LIST=core,imgproc,dnn,objdetect,wechat_qrcode",
        "-DBUILD_TESTS=OFF",
        "-DBUILD_PERF_TESTS=OFF",
        "-DBUILD_EXAMPLES=OFF",
        "-DBUILD_DOCS=OFF",
        "-DBUILD_JAVA=OFF",
        "-DBUILD_opencv_apps=OFF",
        "-DBUILD_opencv_python2=OFF",
        "-DBUILD_opencv_python3=OFF",
        "-DWITH_FFMPEG=OFF",
        "-DWITH_GTK=OFF",
        "-DWITH_QT=OFF",
        "-DWITH_CUDA=OFF",
        "-DWITH_OPENCL=OFF",
        "-DWITH_IPP=OFF",
        "-DWITH_ITT=OFF",
        "-DWITH_EIGEN=OFF",
        "-DWITH_LAPACK=OFF",
        "-DWITH_WEBP=OFF",
        "-DWITH_TIFF=OFF",
        "-DWITH_OPENJPEG=OFF",
        "-DWITH_OPENEXR=OFF",
        "-DWITH_JASPER=OFF",
        "-DWITH_PNG=OFF",
        "-DWITH_JPEG=OFF",
        "-DWITH_ADE=OFF",
        "-DWITH_PROTOBUF=ON",
        "-DBUILD_PROTOBUF=ON"
    )
    if ($Arch -eq "arm64") {
        $OpenCVCMakeArgs += @(
            "-DCMAKE_SYSTEM_NAME=Windows",
            "-DCMAKE_SYSTEM_PROCESSOR=ARM64",
            "-DCPU_BASELINE=NEON",
            "-DCPU_DISPATCH="
        )
    }
    & cmake @OpenCVCMakeArgs
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "== Building and installing static OpenCV..."
    & cmake --build $OpenCVBuild --config Release --target install --parallel
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} else {
    Write-Host "== Reusing cached static OpenCV in $OpenCVInstall"
}

Write-Host "== Building wechat_qrcode_bridge ($CmakeArch)..."
$TargetOpenCVConfig = Get-ChildItem -Path $OpenCVInstall -Filter "OpenCVConfig.cmake" -Recurse |
    Where-Object { $_.DirectoryName -ne $OpenCVInstall } |
    Select-Object -First 1
if (-not $TargetOpenCVConfig) {
    throw "Expected target OpenCVConfig.cmake under $OpenCVInstall"
}
$OpenCVDirForBridge = $TargetOpenCVConfig.DirectoryName
Write-Host "== Using OpenCV_DIR: $OpenCVDirForBridge"

$BridgeSrc = Join-Path $RepoRoot "native\wechat_qrcode_bridge"
& cmake -S $BridgeSrc -B $BridgeBuild `
    -A $CmakeArch `
    -DCMAKE_BUILD_TYPE=Release `
    "-DOpenCV_DIR=$OpenCVDirForBridge" `
    -DOpenCV_STATIC=ON
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

& cmake --build $BridgeBuild --config Release --parallel
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$BuiltDll = Join-Path $BridgeBuild "Release\wechat_qrcode_bridge.dll"
if (-not (Test-Path $BuiltDll)) {
    throw "Expected bridge DLL not found: $BuiltDll"
}

$DestDll = Join-Path $OutDir "wechat_qrcode_bridge.dll"
Copy-Item $BuiltDll $DestDll -Force
Write-Host "== Built $DestDll"
