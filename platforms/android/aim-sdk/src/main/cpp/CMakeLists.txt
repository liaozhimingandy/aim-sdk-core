cmake_minimum_required(VERSION 3.22)

project("aim_sdk_jni" C)

# 头文件由 Go 构建产出：build/android/<abi>/aim_unified.h（见 scripts/build-android-abi.sh）。
# 这里把它和本仓库的固定头文件都加入 include 路径。
include_directories(
    ${CMAKE_CURRENT_SOURCE_DIR}/include
    ${CMAKE_CURRENT_SOURCE_DIR}/../../../../../../build/android/${ANDROID_ABI}
)

add_library(aim_jni SHARED
    aim_jni.c
)

# libaim_sdk.so 由 Go Core 预构建，位于 jniLibs/<abi>/libaim_sdk.so。
# IMPORTED_NO_SONAME 让链接器写入 DT_NEEDED=libaim_sdk.so；否则 CMake 会把
# 构建机上的绝对路径写进 libaim_jni.so，安装到真机后 dlopen 会找不到库。
add_library(aim_sdk SHARED IMPORTED)
set_target_properties(aim_sdk PROPERTIES
    IMPORTED_LOCATION ${CMAKE_CURRENT_SOURCE_DIR}/../jniLibs/${ANDROID_ABI}/libaim_sdk.so
    IMPORTED_NO_SONAME TRUE
)

target_link_libraries(aim_jni aim_sdk log)
