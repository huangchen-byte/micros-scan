#include "bridge.h"

#include <opencv2/core.hpp>
#include <opencv2/wechat_qrcode.hpp>

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <exception>
#include <string>
#include <vector>

#ifdef _WIN32
#ifndef WIN32_LEAN_AND_MEAN
#define WIN32_LEAN_AND_MEAN
#endif
#ifndef NOMINMAX
#define NOMINMAX
#endif
#include <windows.h>
#endif

struct WQRHandle {
    cv::Ptr<cv::wechat_qrcode::WeChatQRCode> detector;
};

namespace {

void write_err(char* err_buf, int32_t err_buf_len, const char* msg) {
    if (!err_buf || err_buf_len <= 0) {
        return;
    }
    if (!msg) {
        err_buf[0] = '\0';
        return;
    }
    std::snprintf(err_buf, static_cast<size_t>(err_buf_len), "%s", msg);
}

char* dup_cstr(const std::string& s) {
    char* p = static_cast<char*>(std::malloc(s.size() + 1));
    if (!p) {
        return nullptr;
    }
    if (!s.empty()) {
        std::memcpy(p, s.data(), s.size());
    }
    p[s.size()] = '\0';
    return p;
}

bool extract_points(const cv::Mat& corners, float out_pts[8]) {
    if (corners.empty()) {
        return false;
    }
    cv::Mat float_mat;
    if (corners.depth() == CV_32F) {
        float_mat = corners;
    } else {
        corners.convertTo(float_mat, CV_32F);
    }
    if (!float_mat.isContinuous()) {
        float_mat = float_mat.clone();
    }
    // WeChatQRCode returns 4x2 CV_32FC1 or 4x1 CV_32FC2: total * channels == 8 floats.
    const size_t total_floats = float_mat.total() * static_cast<size_t>(float_mat.channels());
    if (total_floats < 8) {
        return false;
    }
    const float* src = float_mat.ptr<float>();
    for (int i = 0; i < 8; ++i) {
        out_pts[i] = src[i];
    }
    return true;
}

#ifdef _WIN32
std::wstring strip_win32_long_prefix(const std::wstring& path) {
    if (path.size() >= 8 &&
        path.compare(0, 4, L"\\\\?\\") == 0 &&
        (path[4] == L'U' || path[4] == L'u') &&
        (path[5] == L'N' || path[5] == L'n') &&
        (path[6] == L'C' || path[6] == L'c') &&
        path[7] == L'\\') {
        return L"\\\\" + path.substr(8);
    }
    if (path.size() >= 4 && path.compare(0, 4, L"\\\\?\\") == 0) {
        return path.substr(4);
    }
    return path;
}

std::wstring add_win32_long_prefix(const std::wstring& path) {
    if (path.compare(0, 4, L"\\\\?\\") == 0 || path.compare(0, 4, L"\\\\.\\") == 0) {
        return path;
    }
    if (path.size() >= 2 && path[0] == L'\\' && path[1] == L'\\') {
        return L"\\\\?\\UNC\\" + path.substr(2);
    }
    if (path.size() >= 3 && path[1] == L':' && (path[2] == L'\\' || path[2] == L'/')) {
        return L"\\\\?\\" + path;
    }
    return path;
}

bool try_wide_to_opencv_acp(const std::wstring& raw_wpath, std::string& out_acp) {
    const std::wstring wpath = strip_win32_long_prefix(raw_wpath);
    if (wpath.empty()) {
        return false;
    }

    const UINT acp = ::GetACP();
    const DWORD flags = (acp == CP_UTF8) ? 0 : WC_NO_BEST_FIT_CHARS;
    BOOL used_default = FALSE;
    BOOL* used_default_ptr = (acp == CP_UTF8) ? nullptr : &used_default;

    const int needed = ::WideCharToMultiByte(
        acp, flags, wpath.c_str(), -1, nullptr, 0, nullptr, used_default_ptr
    );
    if (needed <= 1 || used_default) {
        return false;
    }

    std::vector<char> buf(static_cast<size_t>(needed), '\0');
    used_default = FALSE;
    const int written = ::WideCharToMultiByte(
        acp, flags, wpath.c_str(), -1, buf.data(), needed, nullptr, used_default_ptr
    );
    if (written <= 1 || used_default) {
        return false;
    }

    WIN32_FILE_ATTRIBUTE_DATA attrs;
    if (!::GetFileAttributesExA(buf.data(), GetFileExInfoStandard, &attrs)) {
        return false;
    }
    out_acp.assign(buf.data(), static_cast<size_t>(written - 1));
    return true;
}
#endif

std::string resolve_opencv_path(const char* utf8_path) {
    if (!utf8_path || utf8_path[0] == '\0') {
        return std::string();
    }
#ifdef _WIN32
    const int wlen = ::MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, utf8_path, -1, nullptr, 0);
    if (wlen <= 1) {
        return std::string(utf8_path);
    }
    std::vector<wchar_t> wbuf(static_cast<size_t>(wlen), L'\0');
    if (::MultiByteToWideChar(CP_UTF8, MB_ERR_INVALID_CHARS, utf8_path, -1, wbuf.data(), wlen) <= 1) {
        return std::string(utf8_path);
    }
    const std::wstring wpath(wbuf.data(), static_cast<size_t>(wlen - 1));

    std::string resolved;
    if (try_wide_to_opencv_acp(wpath, resolved)) {
        return resolved;
    }

    const std::wstring long_wpath = add_win32_long_prefix(wpath);
    const DWORD slen = ::GetShortPathNameW(long_wpath.c_str(), nullptr, 0);
    if (slen > 1) {
        std::vector<wchar_t> sbuf(static_cast<size_t>(slen), L'\0');
        const DWORD copied = ::GetShortPathNameW(long_wpath.c_str(), sbuf.data(), slen);
        if (copied > 0 && copied < slen) {
            const std::wstring short_wpath(sbuf.data(), static_cast<size_t>(copied));
            if (try_wide_to_opencv_acp(short_wpath, resolved)) {
                return resolved;
            }
        }
    }
#endif
    return std::string(utf8_path);
}

}  // namespace

extern "C" {

WQR_API WQRHandle* wqr_create(
    const char* detect_prototxt,
    const char* detect_caffemodel,
    const char* sr_prototxt,
    const char* sr_caffemodel,
    char* err_buf,
    int32_t err_buf_len
) {
    write_err(err_buf, err_buf_len, "");
    if (!detect_prototxt || !detect_caffemodel || !sr_prototxt || !sr_caffemodel) {
        write_err(err_buf, err_buf_len, "wqr_create: model path argument is null");
        return nullptr;
    }
    try {
        auto det = cv::makePtr<cv::wechat_qrcode::WeChatQRCode>(
            resolve_opencv_path(detect_prototxt),
            resolve_opencv_path(detect_caffemodel),
            resolve_opencv_path(sr_prototxt),
            resolve_opencv_path(sr_caffemodel)
        );
        auto* handle = new WQRHandle();
        handle->detector = det;
        return handle;
    } catch (const std::exception& ex) {
        write_err(err_buf, err_buf_len, ex.what());
        return nullptr;
    } catch (...) {
        write_err(err_buf, err_buf_len, "wqr_create: unknown native exception");
        return nullptr;
    }
}

WQR_API int32_t wqr_detect_and_decode(
    WQRHandle* handle,
    const uint8_t* data,
    int32_t width,
    int32_t height,
    int32_t stride,
    int32_t channels,
    WQRResultList* out_list,
    char* err_buf,
    int32_t err_buf_len
) {
    write_err(err_buf, err_buf_len, "");
    if (out_list) {
        out_list->items = nullptr;
        out_list->count = 0;
        out_list->_pad = 0;
    }
    if (!handle || !handle->detector) {
        write_err(err_buf, err_buf_len, "wqr_detect_and_decode: invalid handle");
        return 1;
    }
    if (!data || width <= 0 || height <= 0 || !out_list) {
        write_err(err_buf, err_buf_len, "wqr_detect_and_decode: invalid image parameters");
        return 2;
    }
    if (channels != 1 && channels != 3) {
        write_err(err_buf, err_buf_len, "wqr_detect_and_decode: channels must be 1 or 3");
        return 3;
    }
    const int min_stride = width * channels;
    if (stride <= 0) {
        stride = min_stride;
    } else if (stride < min_stride) {
        write_err(err_buf, err_buf_len, "wqr_detect_and_decode: stride smaller than width * channels");
        return 4;
    }

    try {
        const int cv_type = (channels == 1) ? CV_8UC1 : CV_8UC3;
        cv::Mat img(height, width, cv_type, const_cast<uint8_t*>(data), static_cast<size_t>(stride));

        std::vector<cv::Mat> points;
        std::vector<std::string> texts = handle->detector->detectAndDecode(img, points);

        std::vector<size_t> valid_indices;
        valid_indices.reserve(texts.size());
        for (size_t i = 0; i < texts.size(); ++i) {
            if (!texts[i].empty()) {
                valid_indices.push_back(i);
            }
        }

        if (valid_indices.empty()) {
            return 0;
        }

        WQRItem* items = static_cast<WQRItem*>(std::calloc(valid_indices.size(), sizeof(WQRItem)));
        if (!items) {
            write_err(err_buf, err_buf_len, "wqr_detect_and_decode: out of memory");
            return 5;
        }

        for (size_t out_i = 0; out_i < valid_indices.size(); ++out_i) {
            const size_t src_i = valid_indices[out_i];
            items[out_i].text = dup_cstr(texts[src_i]);
            if (!items[out_i].text) {
                out_list->items = items;
                out_list->count = static_cast<int32_t>(out_i);
                wqr_free_result(out_list);
                write_err(err_buf, err_buf_len, "wqr_detect_and_decode: out of memory");
                return 5;
            }
            if (src_i < points.size() && extract_points(points[src_i], items[out_i].points)) {
                items[out_i].has_points = 1;
            } else {
                items[out_i].has_points = 0;
            }
            items[out_i]._pad = 0;
        }

        out_list->items = items;
        out_list->count = static_cast<int32_t>(valid_indices.size());
        return 0;
    } catch (const std::exception& ex) {
        write_err(err_buf, err_buf_len, ex.what());
        return 6;
    } catch (...) {
        write_err(err_buf, err_buf_len, "wqr_detect_and_decode: unknown native exception");
        return 6;
    }
}

WQR_API void wqr_free_result(WQRResultList* list) {
    if (!list) {
        return;
    }
    if (list->items) {
        for (int32_t i = 0; i < list->count; ++i) {
            std::free(list->items[i].text);
            list->items[i].text = nullptr;
        }
        std::free(list->items);
        list->items = nullptr;
    }
    list->count = 0;
}

WQR_API void wqr_destroy(WQRHandle* handle) {
    delete handle;
}

}  // extern "C"
