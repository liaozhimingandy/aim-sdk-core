version = "26.12.1-beta"

plugins {
    id("com.android.library") version "9.5.3"
}

val skipNative = providers.gradleProperty("aimSkipNative").orNull == "true"

android {
    namespace = "im.aim.sdk"
    compileSdk = 36
    if (!skipNative) {
        // CI installs only this NDK; without an explicit version AGP looks for its
        // own default NDK and fails before CMake even starts.
        ndkVersion = "27.0.12077973"
    }

    defaultConfig {
        minSdk = 24
        consumerProguardFiles("consumer-rules.pro")

        if (!skipNative) {
            externalNativeBuild {
                cmake {
                    cppFlags += "-std=c11"
                    arguments += "-DANDROID_STL=c++_shared"
                }
            }
        }
        ndk {
            // Go c-shared 产物按 ABI 分别构建后放到 jniLibs。
            abiFilters += listOf("arm64-v8a", "armeabi-v7a", "x86_64")
        }
    }

    if (!skipNative) {
        externalNativeBuild {
            cmake {
                path = file("src/main/cpp/CMakeLists.txt")
                version = "3.22.1"
            }
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    packaging {
        jniLibs { useLegacyPackaging = false }
    }
}

dependencies {
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.8.1")
    implementation("androidx.lifecycle:lifecycle-process:2.7.0")
    implementation("androidx.lifecycle:lifecycle-common:2.7.0")
    // LiveKit 官方 Android SDK：媒体采集/渲染/播放全部由它负责。
    api("io.livekit:livekit-android:2.4.0")
}

