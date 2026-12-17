param(
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    [string]$OpenCVVersion = "4.9.0",
    [string]$LlvmMingwDir = "",
    [string]$CacheRoot = ""
)

$ErrorActionPreference = "Stop"

$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if ([string]::IsNullOrWhiteSpace($CacheRoot)) {
    $CacheRoot = Join-Path $RepoRoot "build\native-cache\windows-$Arch"
}
if ([string]::IsNullOrWhiteSpace($LlvmMingwDir)) {
    $LlvmMingwDir = $env:LLVM_MINGW_DIR
}
if ([string]::IsNullOrWhiteSpace($LlvmMingwDir) -or -not (Test-Path $LlvmMingwDir)) {
    throw "LLVM_MINGW_DIR is not set or does not exist. Pass -LlvmMingwDir <path> or set LLVM_MINGW_DIR."
}

$Triple = if ($Arch -eq "arm64") { "aarch64-w64-mingw32" } else { "x86_64-w64-mingw32" }
$CmakeProcessor = if ($Arch -eq "arm64") { "ARM64" } else { "AMD64" }

$BinDir = Join-Path $LlvmMingwDir "bin"
$CC = (Join-Path $BinDir "$Triple-gcc.exe").Replace("\", "/")
$CXX = (Join-Path $BinDir "$Triple-g++.exe").Replace("\", "/")
$AR = (Join-Path $BinDir "$Triple-ar.exe").Replace("\", "/")
$RANLIB = (Join-Path $BinDir "$Triple-ranlib.exe").Replace("\", "/")
$RC = (Join-Path $BinDir "$Triple-windres.exe").Replace("\", "/")

foreach ($tool in @($CC, $CXX, $AR, $RANLIB, $RC)) {
    if (-not (Test-Path $tool)) {
        throw "Required llvm-mingw tool not found: $tool"
    }
}

$OpenCVInstall = Join-Path $CacheRoot "opencv-install"
$OpenCVSrcRoot = Join-Path $CacheRoot "src"
$OpenCVDir = Join-Path $OpenCVSrcRoot "opencv-$OpenCVVersion"
$ContribDir = Join-Path $OpenCVSrcRoot "opencv_contrib-$OpenCVVersion"
$OpenCVBuild = Join-Path $CacheRoot "opencv-build"
$EngineBuild = Join-Path $CacheRoot "engine-build"

New-Item -ItemType Directory -Force -Path $OpenCVSrcRoot, $OpenCVBuild, $EngineBuild | Out-Null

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

    Write-Host "== Patching OpenCV wechat_qrcode for in-memory model loading..."
    & go run (Join-Path $RepoRoot "tools\patch-opencv") $ContribDir
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "== Configuring minimal static OpenCV (windows/$Arch via llvm-mingw $Triple)..."
    $OpenCVCMakeArgs = @(
        "-S", $OpenCVDir,
        "-B", $OpenCVBuild,
        "-G", "Ninja",
        "-DCMAKE_BUILD_TYPE=Release",
        "-DCMAKE_SYSTEM_NAME=Windows",
        "-DCMAKE_SYSTEM_PROCESSOR=$CmakeProcessor",
        "-DCMAKE_C_COMPILER=$CC",
        "-DCMAKE_CXX_COMPILER=$CXX",
        "-DCMAKE_AR=$AR",
        "-DCMAKE_RANLIB=$RANLIB",
        "-DCMAKE_RC_COMPILER=$RC",
        "-DCMAKE_INSTALL_PREFIX=$($OpenCVInstall.Replace('\', '/'))",
        "-DBUILD_SHARED_LIBS=OFF",
        "-DOPENCV_EXTRA_MODULES_PATH=$($ContribDir.Replace('\', '/'))/modules",
        "-DBUILD_LIST=core,imgproc,dnn,objdetect,wechat_qrcode",
        "-DBUILD_TESTS=OFF",
        "-DBUILD_PERF_TESTS=OFF",
        "-DBUILD_EXAMPLES=OFF",
        "-DBUILD_DOCS=OFF",
        "-DBUILD_JAVA=OFF",
        "-DBUILD_opencv_apps=OFF",
        "-DBUILD_opencv_python2=OFF",
        "-DBUILD_opencv_python3=OFF",
        "-DENABLE_PRECOMPILED_HEADERS=OFF",
        "-DWITH_FFMPEG=OFF",
        "-DWITH_GSTREAMER=OFF",
        "-DWITH_DIRECTX=OFF",
        "-DWITH_MSMF=OFF",
        "-DWITH_DSHOW=OFF",
        "-DWITH_WIN32UI=OFF",
        "-DWITH_OBSENSOR=OFF",
        "-DWITH_GTK=OFF",
        "-DWITH_QT=OFF",
        "-DWITH_CUDA=OFF",
        "-DWITH_OPENCL=OFF",
        "-DWITH_IPP=OFF",
        "-DWITH_ITT=OFF",
        "-DWITH_CAROTENE=OFF",
        "-DCMAKE_CXX_FLAGS=-D_USE_MATH_DEFINES",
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
        "-DBUILD_ZLIB=ON",
        "-DWITH_PROTOBUF=ON",
        "-DBUILD_PROTOBUF=ON",
        "-DCPU_DISPATCH="
    )
    if ($Arch -eq "arm64") {
        $OpenCVCMakeArgs += @("-DCPU_BASELINE=NEON")
    } else {
        $OpenCVCMakeArgs += @("-DCPU_BASELINE=SSE3")
    }

    & cmake @OpenCVCMakeArgs
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "== Building and installing static OpenCV..."
    & cmake --build $OpenCVBuild --parallel
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    & cmake --install $OpenCVBuild
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} else {
    Write-Host "== Reusing cached static OpenCV in $OpenCVInstall"
}

Write-Host "== Building static qr_engine (windows/$Arch)..."
$TargetOpenCVConfig = Get-ChildItem -Path $OpenCVInstall -Filter "OpenCVConfig.cmake" -Recurse |
    Where-Object { $_.DirectoryName -ne $OpenCVInstall } |
    Select-Object -First 1
if (-not $TargetOpenCVConfig) {
    $TargetOpenCVConfig = Get-ChildItem -Path $OpenCVInstall -Filter "OpenCVConfig.cmake" -Recurse | Select-Object -First 1
}
if (-not $TargetOpenCVConfig) {
    throw "Expected OpenCVConfig.cmake under $OpenCVInstall"
}
$OpenCVDirForEngine = $TargetOpenCVConfig.DirectoryName.Replace("\", "/")
Write-Host "== Using OpenCV_DIR: $OpenCVDirForEngine"

$EngineSrc = Join-Path $RepoRoot "native\qr_engine"
& cmake -S $EngineSrc -B $EngineBuild `
    -G Ninja `
    -DCMAKE_BUILD_TYPE=Release `
    -DCMAKE_SYSTEM_NAME=Windows `
    -DCMAKE_SYSTEM_PROCESSOR=$CmakeProcessor `
    "-DCMAKE_C_COMPILER=$CC" `
    "-DCMAKE_CXX_COMPILER=$CXX" `
    "-DCMAKE_AR=$AR" `
    "-DCMAKE_RANLIB=$RANLIB" `
    "-DCMAKE_RC_COMPILER=$RC" `
    "-DOpenCV_DIR=$OpenCVDirForEngine" `
    -DOpenCV_STATIC=ON
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

& cmake --build $EngineBuild --parallel
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$EngineLib = (Join-Path $EngineBuild "libqr_engine.a").Replace("\", "/")
if (-not (Test-Path $EngineLib)) {
    throw "Expected static library not found: $EngineLib"
}

$OpenCVArchives = Get-ChildItem -Path $OpenCVInstall -Filter "*.a" -Recurse |
    Sort-Object FullName |
    ForEach-Object { $_.FullName.Replace("\", "/") }

if (-not $OpenCVArchives -or $OpenCVArchives.Count -eq 0) {
    throw "No static OpenCV .a archives found under $OpenCVInstall"
}

$AllArchives = @($EngineLib) + @($OpenCVArchives)
$ArchiveFlags = ($AllArchives -join " ")
$LdFlags = "-Wl,--start-group $ArchiveFlags -Wl,--end-group -Wl,-Bstatic -lc++ -lunwind -lpthread -Wl,-Bdynamic -lws2_32 -lole32 -loleaut32 -luuid -lcomctl32 -lgdi32 -luser32 -lkernel32 -ladvapi32 -lshell32 -lbcrypt"

$CgoEnvPath = Join-Path $CacheRoot "cgo.env"
$EnvContent = @(
    "export CGO_ENABLED=1",
    "export CC=`"$CC`"",
    "export CXX=`"$CXX`"",
    "export CGO_LDFLAGS=`"$LdFlags`""
) -join "`n"
$EnvContent += "`n"

[System.IO.File]::WriteAllText($CgoEnvPath, $EnvContent, (New-Object System.Text.UTF8Encoding($false)))
Write-Host "== Wrote $CgoEnvPath ($($OpenCVArchives.Count) OpenCV archives)"
