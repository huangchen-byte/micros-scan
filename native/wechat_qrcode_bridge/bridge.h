#pragma once
#include <stdint.h>

#ifdef _WIN32
  #define WQR_API __declspec(dllexport)
#else
  #define WQR_API __attribute__((visibility("default")))
#endif

#ifdef __cplusplus
extern "C" {
#endif

typedef struct WQRHandle WQRHandle;

typedef struct WQRItem {
    char* text;        // UTF-8 null-terminated string (8 bytes, offset 0)
    float points[8];   // 4 corner points [x0,y0, x1,y1, x2,y2, x3,y3] (32 bytes, offset 8..39)
    int32_t has_points;// 1 if valid corners present, 0 otherwise (4 bytes, offset 40..43)
    int32_t _pad;      // explicit padding for 64-bit alignment (4 bytes, offset 44..47)
} WQRItem;

typedef struct WQRResultList {
    WQRItem* items;    // array of count WQRItem (8 bytes, offset 0)
    int32_t count;     // number of decoded QR codes (4 bytes, offset 8..11)
    int32_t _pad;      // explicit padding (4 bytes, offset 12..15)
} WQRResultList;

// Create a WeChatQRCode detector instance from 4 Caffe model file paths.
// Returns NULL on failure and writes a diagnostic message to err_buf.
WQR_API WQRHandle* wqr_create(
    const char* detect_prototxt,
    const char* detect_caffemodel,
    const char* sr_prototxt,
    const char* sr_caffemodel,
    char* err_buf,
    int32_t err_buf_len
);

// Detect and decode QR codes from an 8-bit BGR (channels=3) or Gray (channels=1) buffer.
// Returns 0 on success, non-zero on error and writes a diagnostic message to err_buf.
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
);

// Free memory allocated inside WQRResultList by wqr_detect_and_decode.
WQR_API void wqr_free_result(WQRResultList* list);

// Destroy a WQRHandle instance created by wqr_create.
WQR_API void wqr_destroy(WQRHandle* handle);

#ifdef __cplusplus
}
#endif
