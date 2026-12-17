#ifndef MICROS_SCAN_QR_ENGINE_H
#define MICROS_SCAN_QR_ENGINE_H

#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

typedef struct QREHandle QREHandle;

typedef struct QREItem {
    char* text;
    float points[8];
    int32_t has_points;
    int32_t _pad;
} QREItem;

typedef struct QREResultList {
    QREItem* items;
    int32_t count;
    int32_t _pad;
} QREResultList;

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
);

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
);

void qre_free_result(QREResultList* list);

void qre_destroy(QREHandle* handle);

#ifdef __cplusplus
}
#endif

#endif  // MICROS_SCAN_QR_ENGINE_H
