plugins {
    alias(libs.plugins.android.library)
}

val probeAbi = providers.gradleProperty("probeAbi").orElse("arm64-v8a").get()
require(probeAbi in setOf("arm64-v8a", "x86_64")) { "Unsupported probe ABI" }
val nativeOutput = layout.buildDirectory.dir("generated/jniLibs/$probeAbi")
val buildGoCore by tasks.registering(Exec::class) {
    val omniRoot = rootProject.projectDir.parentFile
    inputs.dir(omniRoot.resolve("core"))
    inputs.property("probeAbi", probeAbi)
    inputs.file(omniRoot.resolve("toolchain.json"))
    inputs.file(omniRoot.resolve("scripts/build-omnicore-android.ps1"))
    inputs.file(omniRoot.resolve("scripts/prepare-patched-core.ps1"))
    outputs.files(nativeOutput.map { it.file("libchaindesk_core.so") }, nativeOutput.map { it.file("libchaindesk_core.h") })
    commandLine("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", omniRoot.resolve("scripts/build-omnicore-android.ps1"), "-Abi", probeAbi)
}

android {
    namespace = "dev.chaindesk.core"
    compileSdk { version = release(37) }
    buildToolsVersion = "36.0.0"
    ndkVersion = "28.2.13676358"

    defaultConfig {
        minSdk = 26
        ndk { abiFilters += probeAbi }
    }

    externalNativeBuild {
        cmake {
            path = file("src/main/cpp/CMakeLists.txt")
            version = "3.31.6"
        }
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

tasks.configureEach {
    if (name.startsWith("configureCMake") || name.startsWith("buildCMake")) {
        dependsOn(buildGoCore)
    }
}
