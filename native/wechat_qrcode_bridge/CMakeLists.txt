cmake_minimum_required(VERSION 3.18)
project(wechat_qrcode_bridge LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

if(MSVC)
    set(CMAKE_MSVC_RUNTIME_LIBRARY "MultiThreaded$<$<CONFIG:Debug>:Debug>")
endif()

if(UNIX)
    find_package(Iconv QUIET)
endif()

find_package(OpenCV REQUIRED COMPONENTS core imgproc dnn objdetect wechat_qrcode)

add_library(wechat_qrcode_bridge SHARED
    bridge.cpp
    bridge.h
)

target_include_directories(wechat_qrcode_bridge PRIVATE ${OpenCV_INCLUDE_DIRS})
target_link_libraries(wechat_qrcode_bridge PRIVATE ${OpenCV_LIBS})

if(UNIX AND NOT APPLE)
    target_link_options(wechat_qrcode_bridge PRIVATE
        -static-libstdc++
        -static-libgcc
        -Wl,--exclude-libs,ALL
    )
    set_target_properties(wechat_qrcode_bridge PROPERTIES
        CXX_VISIBILITY_PRESET hidden
        VISIBILITY_INLINES_HIDDEN ON
    )
endif()

set_target_properties(wechat_qrcode_bridge PROPERTIES
    OUTPUT_NAME "wechat_qrcode_bridge"
)
