#!/usr/bin/env bash
set -euo pipefail

ARCH="${1:-amd64}"
OPENCV_VERSION="${OPENCV_VERSION:-4.9.0}"

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE_ROOT="${CACHE_ROOT:-$REPO_ROOT/build/native-cache/linux-${ARCH}}"

OPENCV_INSTALL="$CACHE_ROOT/opencv-install"
OPENCV_SRC_ROOT="$CACHE_ROOT/src"
OPENCV_DIR="$OPENCV_SRC_ROOT/opencv-$OPENCV_VERSION"
CONTRIB_DIR="$OPENCV_SRC_ROOT/opencv_contrib-$OPENCV_VERSION"
OPENCV_BUILD="$CACHE_ROOT/opencv-build"
ENGINE_BUILD="$CACHE_ROOT/engine-build"

mkdir -p "$OPENCV_SRC_ROOT" "$OPENCV_BUILD" "$ENGINE_BUILD"

if [ ! -f "$OPENCV_INSTALL/lib/cmake/opencv4/OpenCVConfig.cmake" ] && [ ! -f "$OPENCV_INSTALL/lib64/cmake/opencv4/OpenCVConfig.cmake" ]; then
    if [ ! -d "$OPENCV_DIR" ]; then
        echo "== Cloning OpenCV $OPENCV_VERSION..."
        git clone --depth 1 --branch "$OPENCV_VERSION" https://github.com/opencv/opencv.git "$OPENCV_DIR"
    fi
    if [ ! -d "$CONTRIB_DIR" ]; then
        echo "== Cloning opencv_contrib $OPENCV_VERSION..."
        git clone --depth 1 --branch "$OPENCV_VERSION" https://github.com/opencv/opencv_contrib.git "$CONTRIB_DIR"
    fi

    echo "== Patching OpenCV wechat_qrcode for in-memory model loading..."
    go run "$REPO_ROOT/tools/patch-opencv" "$CONTRIB_DIR"

    echo "== Configuring minimal static OpenCV (linux/$ARCH)..."
    cmake -S "$OPENCV_DIR" -B "$OPENCV_BUILD" \
        -G Ninja \
        -DCMAKE_BUILD_TYPE=Release \
        -DCMAKE_INSTALL_PREFIX="$OPENCV_INSTALL" \
        -DCMAKE_POSITION_INDEPENDENT_CODE=ON \
        -DBUILD_SHARED_LIBS=OFF \
        -DOPENCV_EXTRA_MODULES_PATH="$CONTRIB_DIR/modules" \
        -DBUILD_LIST=core,imgproc,dnn,objdetect,wechat_qrcode \
        -DBUILD_TESTS=OFF \
        -DBUILD_PERF_TESTS=OFF \
        -DBUILD_EXAMPLES=OFF \
        -DBUILD_DOCS=OFF \
        -DBUILD_JAVA=OFF \
        -DBUILD_opencv_apps=OFF \
        -DBUILD_opencv_python2=OFF \
        -DBUILD_opencv_python3=OFF \
        -DENABLE_PRECOMPILED_HEADERS=OFF \
        -DWITH_FFMPEG=OFF \
        -DWITH_GTK=OFF \
        -DWITH_QT=OFF \
        -DWITH_CUDA=OFF \
        -DWITH_OPENCL=OFF \
        -DWITH_IPP=OFF \
        -DWITH_ITT=OFF \
        -DWITH_EIGEN=OFF \
        -DWITH_LAPACK=OFF \
        -DWITH_WEBP=OFF \
        -DWITH_TIFF=OFF \
        -DWITH_OPENJPEG=OFF \
        -DWITH_OPENEXR=OFF \
        -DWITH_JASPER=OFF \
        -DWITH_PNG=OFF \
        -DWITH_JPEG=OFF \
        -DWITH_ADE=OFF \
        -DWITH_GSTREAMER=OFF \
        -DWITH_V4L=OFF \
        -DWITH_1394=OFF \
        -DBUILD_ZLIB=ON \
        -DWITH_PROTOBUF=ON \
        -DBUILD_PROTOBUF=ON

    JOBS="$(nproc 2>/dev/null || echo 4)"
    echo "== Building and installing static OpenCV (-j$JOBS)..."
    cmake --build "$OPENCV_BUILD" --parallel "$JOBS"
    cmake --install "$OPENCV_BUILD"
else
    echo "== Reusing cached static OpenCV in $OPENCV_INSTALL"
fi

echo "== Building static qr_engine (linux/$ARCH)..."
cmake -S "$REPO_ROOT/native/qr_engine" -B "$ENGINE_BUILD" \
    -G Ninja \
    -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_PREFIX_PATH="$OPENCV_INSTALL"
cmake --build "$ENGINE_BUILD" --parallel "$(nproc 2>/dev/null || echo 4)"

ENGINE_LIB="$ENGINE_BUILD/libqr_engine.a"
if [ ! -f "$ENGINE_LIB" ]; then
    echo "error: expected $ENGINE_LIB not found" >&2
    exit 1
fi

mapfile -t OPENCV_ARCHIVES < <(find "$OPENCV_INSTALL" -type f -name '*.a' | sort)
if [ "${#OPENCV_ARCHIVES[@]}" -eq 0 ]; then
    echo "error: no static OpenCV archives found in $OPENCV_INSTALL" >&2
    exit 1
fi

LDFLAGS="-Wl,--start-group $ENGINE_LIB"
for lib in "${OPENCV_ARCHIVES[@]}"; do
    LDFLAGS="$LDFLAGS $lib"
done
LDFLAGS="$LDFLAGS -Wl,--end-group -static-libstdc++ -static-libgcc -lstdc++ -lm -lpthread -ldl"

CGO_ENV="$CACHE_ROOT/cgo.env"
cat > "$CGO_ENV" <<EOF
export CGO_ENABLED=1
export CC=gcc
export CXX=g++
export CGO_LDFLAGS="$LDFLAGS"
EOF

echo "== Wrote $CGO_ENV (${#OPENCV_ARCHIVES[@]} OpenCV archives)"
