package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// patch-opencv patches opencv_contrib/modules/wechat_qrcode in place so that
// models can be initialized directly from in-memory byte buffers without
// writing any model files to disk. The operation is idempotent.
func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: %s <opencv_contrib_dir>\n", os.Args[0])
		os.Exit(2)
	}
	contribDir := os.Args[1]
	modDir := filepath.Join(contribDir, "modules", "wechat_qrcode")

	patches := []struct {
		rel     string
		marker  string
		anchor  string
		replace string
	}{
		{
			rel:    filepath.Join("include", "opencv2", "wechat_qrcode.hpp"),
			marker: "createFromMemory(",
			anchor: "~WeChatQRCode(){};",
			replace: `~WeChatQRCode(){};

    static Ptr<WeChatQRCode> createFromMemory(
        const char* detector_prototxt_buf, size_t detector_prototxt_len,
        const char* detector_caffe_model_buf, size_t detector_caffe_model_len,
        const char* super_resolution_prototxt_buf, size_t super_resolution_prototxt_len,
        const char* super_resolution_caffe_model_buf, size_t super_resolution_caffe_model_len);`,
		},
		{
			rel:    filepath.Join("src", "detector", "ssd_detector.hpp"),
			marker: "initFromBuffer(",
			anchor: "int init(const std::string& proto_path, const std::string& model_path);",
			replace: `int init(const std::string& proto_path, const std::string& model_path);
    int initFromBuffer(const char* proto_buf, size_t proto_len, const char* model_buf, size_t model_len);`,
		},
		{
			rel:    filepath.Join("src", "detector", "ssd_detector.cpp"),
			marker: "SSDDetector::initFromBuffer(",
			anchor: `int SSDDetector::init(const string& proto_path, const string& model_path) {
    net_ = dnn::readNetFromCaffe(proto_path, model_path);
    return 0;
}`,
			replace: `int SSDDetector::init(const string& proto_path, const string& model_path) {
    net_ = dnn::readNetFromCaffe(proto_path, model_path);
    return 0;
}

int SSDDetector::initFromBuffer(const char* proto_buf, size_t proto_len, const char* model_buf, size_t model_len) {
    net_ = dnn::readNetFromCaffe(proto_buf, proto_len, model_buf, model_len);
    return 0;
}`,
		},
		{
			rel:    filepath.Join("src", "scale", "super_scale.hpp"),
			marker: "initFromBuffer(",
			anchor: `int init(const std::string &proto_path, const std::string &model_path);`,
			replace: `int init(const std::string &proto_path, const std::string &model_path);
    int initFromBuffer(const char* proto_buf, size_t proto_len, const char* model_buf, size_t model_len);`,
		},
		{
			rel:    filepath.Join("src", "scale", "super_scale.cpp"),
			marker: "SuperScale::initFromBuffer(",
			anchor: `int SuperScale::init(const std::string &proto_path, const std::string &model_path) {
    srnet_ = dnn::readNetFromCaffe(proto_path, model_path);
    net_loaded_ = true;
    return 0;
}`,
			replace: `int SuperScale::init(const std::string &proto_path, const std::string &model_path) {
    srnet_ = dnn::readNetFromCaffe(proto_path, model_path);
    net_loaded_ = true;
    return 0;
}

int SuperScale::initFromBuffer(const char* proto_buf, size_t proto_len, const char* model_buf, size_t model_len) {
    srnet_ = dnn::readNetFromCaffe(proto_buf, proto_len, model_buf, model_len);
    net_loaded_ = true;
    return 0;
}`,
		},
		{
			rel:    filepath.Join("src", "wechat_qrcode.cpp"),
			marker: "WeChatQRCode::createFromMemory(",
			anchor: `vector<string> WeChatQRCode::detectAndDecode(InputArray img, OutputArrayOfArrays points) {`,
			replace: `Ptr<WeChatQRCode> WeChatQRCode::createFromMemory(
    const char* detector_prototxt_buf, size_t detector_prototxt_len,
    const char* detector_caffe_model_buf, size_t detector_caffe_model_len,
    const char* super_resolution_prototxt_buf, size_t super_resolution_prototxt_len,
    const char* super_resolution_caffe_model_buf, size_t super_resolution_caffe_model_len) {
    Ptr<WeChatQRCode> inst = makePtr<WeChatQRCode>();
    if (detector_prototxt_buf && detector_prototxt_len > 0 &&
        detector_caffe_model_buf && detector_caffe_model_len > 0) {
        inst->p->use_nn_detector_ = true;
        inst->p->detector_ = make_shared<SSDDetector>();
        auto ret = inst->p->detector_->initFromBuffer(
            detector_prototxt_buf, detector_prototxt_len,
            detector_caffe_model_buf, detector_caffe_model_len);
        CV_Assert(ret == 0);
    } else {
        inst->p->use_nn_detector_ = false;
        inst->p->detector_ = NULL;
    }
    inst->p->super_resolution_model_ = make_shared<SuperScale>();
    if (super_resolution_prototxt_buf && super_resolution_prototxt_len > 0 &&
        super_resolution_caffe_model_buf && super_resolution_caffe_model_len > 0) {
        inst->p->use_nn_sr_ = true;
        auto ret = inst->p->super_resolution_model_->initFromBuffer(
            super_resolution_prototxt_buf, super_resolution_prototxt_len,
            super_resolution_caffe_model_buf, super_resolution_caffe_model_len);
        CV_Assert(ret == 0);
    } else {
        inst->p->use_nn_sr_ = false;
    }
    return inst;
}

vector<string> WeChatQRCode::detectAndDecode(InputArray img, OutputArrayOfArrays points) {`,
		},
	}

	for _, p := range patches {
		full := filepath.Join(modDir, p.rel)
		raw, err := os.ReadFile(full)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", full, err)
			os.Exit(1)
		}
		// Normalize CRLF -> LF for reliable matching across Windows/Linux.
		content := strings.ReplaceAll(string(raw), "\r\n", "\n")
		if strings.Contains(content, p.marker) {
			fmt.Printf("already patched: %s\n", p.rel)
			continue
		}
		if !strings.Contains(content, p.anchor) {
			fmt.Fprintf(os.Stderr, "anchor not found in %s\n", full)
			os.Exit(1)
		}
		updated := strings.Replace(content, p.anchor, p.replace, 1)
		if err := os.WriteFile(full, []byte(updated), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write %s: %v\n", full, err)
			os.Exit(1)
		}
		fmt.Printf("patched: %s\n", p.rel)
	}
}
