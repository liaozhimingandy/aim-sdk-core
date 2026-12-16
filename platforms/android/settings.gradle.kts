pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}
dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
        // LiveKit Android pulls com.github.davidliu:audioswitch from JitPack.
        maven { url = uri("https://jitpack.io") }
    }
}
rootProject.name = "aim-android-sdk"
include(":aim-sdk")