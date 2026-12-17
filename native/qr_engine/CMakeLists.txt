cmake_minimum_required(VERSION 3.18)
project(qr_engine LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

if(UNIX)
    find_package(Iconv QUIET)
endif()

find_package(OpenCV REQUIRED COMPONENTS core imgproc dnn objdetect wechat_qrcode)

add_library(qr_engine STATIC
    engine.cpp
    engine.h
)

target_include_directories(qr_engine PRIVATE ${OpenCV_INCLUDE_DIRS})
target_link_libraries(qr_engine PRIVATE ${OpenCV_LIBS})

set_target_properties(qr_engine PROPERTIES
    OUTPUT_NAME "qr_engine"
    POSITION_INDEPENDENT_CODE ON
)
