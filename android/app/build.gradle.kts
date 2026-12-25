plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.compose.compiler)
}

val probeAbi = providers.gradleProperty("probeAbi").orElse("arm64-v8a").get()
require(probeAbi in setOf("arm64-v8a", "x86_64")) { "Unsupported A0 probe ABI" }
val developmentVersionCode = providers.gradleProperty("developmentVersionCode").orElse("13").get().toInt()
require(developmentVersionCode >= 4) { "Development versionCode must not precede version 4" }

android {
    namespace = "dev.chaindesk.android"
    compileSdk { version = release(37) }
    buildToolsVersion = "36.0.0"
    ndkVersion = "28.2.13676358"

    defaultConfig {
        applicationId = "dev.omniproxy.android"
        minSdk = 26
        targetSdk = 37
        versionCode = developmentVersionCode
        versionName = "0.1.0-dev.2"
        testInstrumentationRunner = "dev.chaindesk.android.A0Instrumentation"
        ndk { abiFilters += probeAbi }
    }

    signingConfigs {
        val ksPath = System.getenv("OMNIPROXY_KEYSTORE_PATH")
        if (!ksPath.isNullOrBlank() && file(ksPath).isFile) {
            create("releaseExternal") {
                storeFile = file(ksPath)
                storePassword = System.getenv("OMNIPROXY_KEYSTORE_PASSWORD") ?: ""
                keyAlias = System.getenv("OMNIPROXY_KEY_ALIAS") ?: ""
                keyPassword = System.getenv("OMNIPROXY_KEY_PASSWORD") ?: ""
                enableV1Signing = false
                enableV2Signing = true
                enableV3Signing = true
            }
        }
    }

    buildTypes {
        debug { applicationIdSuffix = ".debug" }
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
            signingConfigs.findByName("releaseExternal")?.let {
                signingConfig = it
            }
        }
    }

    buildFeatures { compose = true }

    packaging {
        jniLibs {
            useLegacyPackaging = false
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation(project(":coreBridge"))
    if (file("libs/hev-socks5-tunnel.aar").exists()) {
        implementation(files("libs/hev-socks5-tunnel.aar"))
    }
    implementation(platform(libs.compose.bom))
    implementation(libs.compose.ui)
    implementation(libs.compose.foundation)
    implementation(libs.compose.material3)
    implementation(libs.activity.compose)
    implementation(libs.coroutines.android)
    testImplementation("junit:junit:4.13.2")
}
