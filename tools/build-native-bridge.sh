#!/usr/bin/env bash
set -euo pipefail

ARCH="${1:-amd64}"
OPENCV_VERSION="${OPENCV_VERSION:-4.9.0}"

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CACHE_ROOT="${CACHE_ROOT:-$REPO_ROOT/build/native-cache/linux-${ARCH}}"
OUT_DIR="${OUT_DIR:-$REPO_ROOT/internal/recognizer/wechat/prebuilt/linux_${ARCH}}"

OPENCV_INSTALL="$CACHE_ROOT/opencv-install"
OPENCV_SRC_ROOT="$CACHE_ROOT/src"
OPENCV_DIR="$OPENCV_SRC_ROOT/opencv-$OPENCV_VERSION"
CONTRIB_DIR="$OPENCV_SRC_ROOT/opencv_contrib-$OPENCV_VERSION"
OPENCV_BUILD="$CACHE_ROOT/opencv-build"
BRIDGE_BUILD="$CACHE_ROOT/bridge-build"

mkdir -p "$OPENCV_SRC_ROOT" "$OPENCV_BUILD" "$BRIDGE_BUILD" "$OUT_DIR"

if [ ! -f "$OPENCV_INSTALL/lib/cmake/opencv4/OpenCVConfig.cmake" ] && [ ! -f "$OPENCV_INSTALL/lib64/cmake/opencv4/OpenCVConfig.cmake" ]; then
    if [ ! -d "$OPENCV_DIR" ]; then
        echo "== Cloning OpenCV $OPENCV_VERSION..."
        git clone --depth 1 --branch "$OPENCV_VERSION" https://github.com/opencv/opencv.git "$OPENCV_DIR"
    fi
    if [ ! -d "$CONTRIB_DIR" ]; then
        echo "== Cloning opencv_contrib $OPENCV_VERSION..."
        git clone --depth 1 --branch "$OPENCV_VERSION" https://github.com/opencv/opencv_contrib.git "$CONTRIB_DIR"
    fi

    echo "== Configuring minimal static OpenCV (linux/$ARCH)..."
    cmake -S "$OPENCV_DIR" -B "$OPENCV_BUILD" \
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
        -DWITH_PROTOBUF=ON \
        -DBUILD_PROTOBUF=ON

    JOBS="$(nproc 2>/dev/null || echo 4)"
    echo "== Building and installing static OpenCV (-j$JOBS)..."
    cmake --build "$OPENCV_BUILD" --parallel "$JOBS"
    cmake --install "$OPENCV_BUILD"
else
    echo "== Reusing cached static OpenCV in $OPENCV_INSTALL"
fi

echo "== Building wechat_qrcode_bridge (linux/$ARCH)..."
cmake -S "$REPO_ROOT/native/wechat_qrcode_bridge" -B "$BRIDGE_BUILD" \
    -DCMAKE_BUILD_TYPE=Release \
    -DCMAKE_PREFIX_PATH="$OPENCV_INSTALL"
cmake --build "$BRIDGE_BUILD" --parallel "$(nproc 2>/dev/null || echo 4)"

BUILT_SO="$BRIDGE_BUILD/libwechat_qrcode_bridge.so"
if [ ! -f "$BUILT_SO" ]; then
    echo "error: expected $BUILT_SO not found" >&2
    exit 1
fi

strip --strip-unneeded "$BUILT_SO" || true
cp "$BUILT_SO" "$OUT_DIR/libwechat_qrcode_bridge.so"
echo "== Built $OUT_DIR/libwechat_qrcode_bridge.so"
