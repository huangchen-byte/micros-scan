#include "engine.h"

#include <opencv2/core.hpp>
#include <opencv2/wechat_qrcode.hpp>

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <exception>
#include <string>
#include <vector>

struct QREHandle {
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

}  // namespace

extern "C" {

QREHandle* qre_create_from_memory(
    const uint8_t* det_cfg,
    size_t det_cfg_len,
    const uint8_t* det_weights,
    size_t det_weights_len,
    const uint8_t* sr_cfg,
    size_t sr_cfg_len,
    const uint8_t* sr_weights,
    size_t sr_weights_len,
    char* err_buf,
    int32_t err_buf_len
) {
    write_err(err_buf, err_buf_len, "");
    if (!det_cfg || det_cfg_len == 0 || !det_weights || det_weights_len == 0 ||
        !sr_cfg || sr_cfg_len == 0 || !sr_weights || sr_weights_len == 0) {
        write_err(err_buf, err_buf_len, "qre_create: invalid model buffer");
        return nullptr;
    }
    try {
        auto det = cv::wechat_qrcode::WeChatQRCode::createFromMemory(
            reinterpret_cast<const char*>(det_cfg), det_cfg_len,
            reinterpret_cast<const char*>(det_weights), det_weights_len,
            reinterpret_cast<const char*>(sr_cfg), sr_cfg_len,
            reinterpret_cast<const char*>(sr_weights), sr_weights_len
        );
        auto* handle = new QREHandle();
        handle->detector = det;
        return handle;
    } catch (const std::exception&) {
        write_err(err_buf, err_buf_len, "qre_create: native init failed");
        return nullptr;
    } catch (...) {
        write_err(err_buf, err_buf_len, "qre_create: unknown native error");
        return nullptr;
    }
}

int32_t qre_detect_and_decode(
    QREHandle* handle,
    const uint8_t* data,
    int32_t width,
    int32_t height,
    int32_t stride,
    int32_t channels,
    QREResultList* out_list,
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
        write_err(err_buf, err_buf_len, "qre_decode: invalid handle");
        return 1;
    }
    if (!data || width <= 0 || height <= 0 || !out_list) {
        write_err(err_buf, err_buf_len, "qre_decode: invalid image parameters");
        return 2;
    }
    if (channels != 1 && channels != 3) {
        write_err(err_buf, err_buf_len, "qre_decode: invalid channels");
        return 3;
    }
    const int min_stride = width * channels;
    if (stride <= 0) {
        stride = min_stride;
    } else if (stride < min_stride) {
        write_err(err_buf, err_buf_len, "qre_decode: invalid stride");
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

        QREItem* items = static_cast<QREItem*>(std::calloc(valid_indices.size(), sizeof(QREItem)));
        if (!items) {
            write_err(err_buf, err_buf_len, "qre_decode: out of memory");
            return 5;
        }

        for (size_t out_i = 0; out_i < valid_indices.size(); ++out_i) {
            const size_t src_i = valid_indices[out_i];
            items[out_i].text = dup_cstr(texts[src_i]);
            if (!items[out_i].text) {
                out_list->items = items;
                out_list->count = static_cast<int32_t>(out_i);
                qre_free_result(out_list);
                write_err(err_buf, err_buf_len, "qre_decode: out of memory");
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
    } catch (const std::exception&) {
        write_err(err_buf, err_buf_len, "qre_decode: native error");
        return 6;
    } catch (...) {
        write_err(err_buf, err_buf_len, "qre_decode: unknown native error");
        return 6;
    }
}

void qre_free_result(QREResultList* list) {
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

void qre_destroy(QREHandle* handle) {
    delete handle;
}

}  // extern "C"
