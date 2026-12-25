# Dependencies

Gradle 8.13, Android Gradle Plugin 8.13.2 and Kotlin Android and Compose plugins 2.2.21 use Apache 2.0.
The app declares versions in `app/build.gradle.kts`. Compose uses BOM 2026.06.01.
Moonlight runs as a separate app.

## App, debug and local test libraries

The table includes transitive modules from `debugUnitTestRuntimeClasspath`.

Group | Modules | License
--- | --- | ---
androidx.activity | activity, activity-compose, activity-ktx | Apache 2.0
androidx.annotation | annotation, annotation-experimental, annotation-jvm | Apache 2.0
androidx.arch.core | core-common, core-runtime | Apache 2.0
androidx.autofill | autofill | Apache 2.0
androidx.camera | camera-camera2, camera-camera2-pipe, camera-common, camera-compose, camera-core, camera-lifecycle | Apache 2.0
androidx.camera.featurecombinationquery | featurecombinationquery | Apache 2.0
androidx.camera.viewfinder | viewfinder-compose, viewfinder-core | Apache 2.0
androidx.collection | collection, collection-jvm, collection-ktx | Apache 2.0
androidx.compose | compose-bom | Apache 2.0
androidx.compose.animation | animation, animation-android, animation-core, animation-core-android | Apache 2.0
androidx.compose.foundation | foundation, foundation-android, foundation-layout, foundation-layout-android | Apache 2.0
androidx.compose.material | material-ripple, material-ripple-android | Apache 2.0
androidx.compose.material3 | material3, material3-android | Apache 2.0
androidx.compose.runtime | runtime, runtime-android, runtime-annotation, runtime-annotation-android, runtime-retain, runtime-retain-android, runtime-saveable, runtime-saveable-android | Apache 2.0
androidx.compose.ui | ui, ui-android, ui-geometry, ui-geometry-android, ui-graphics, ui-graphics-android, ui-text, ui-text-android, ui-tooling, ui-tooling-android, ui-tooling-data, ui-tooling-data-android, ui-tooling-preview, ui-tooling-preview-android, ui-unit, ui-unit-android, ui-util, ui-util-android | Apache 2.0
androidx.concurrent | concurrent-futures, concurrent-futures-ktx | Apache 2.0
androidx.core | core, core-backported-fixes, core-ktx, core-viewtree | Apache 2.0
androidx.customview | customview-poolingcontainer | Apache 2.0
androidx.documentfile | documentfile | Apache 2.0
androidx.dynamicanimation | dynamicanimation | Apache 2.0
androidx.emoji2 | emoji2 | Apache 2.0
androidx.exifinterface | exifinterface | Apache 2.0
androidx.graphics | graphics-path | Apache 2.0
androidx.interpolator | interpolator | Apache 2.0
androidx.legacy | legacy-support-core-utils | Apache 2.0
androidx.lifecycle | lifecycle-common, lifecycle-common-java8, lifecycle-common-jvm, lifecycle-livedata, lifecycle-livedata-core, lifecycle-livedata-core-ktx, lifecycle-process, lifecycle-runtime, lifecycle-runtime-android, lifecycle-runtime-compose, lifecycle-runtime-compose-android, lifecycle-runtime-ktx, lifecycle-runtime-ktx-android, lifecycle-viewmodel, lifecycle-viewmodel-android, lifecycle-viewmodel-compose, lifecycle-viewmodel-compose-android, lifecycle-viewmodel-ktx, lifecycle-viewmodel-savedstate, lifecycle-viewmodel-savedstate-android | Apache 2.0
androidx.loader | loader | Apache 2.0
androidx.localbroadcastmanager | localbroadcastmanager | Apache 2.0
androidx.navigation | navigation-common, navigation-common-android, navigation-compose, navigation-compose-android, navigation-runtime, navigation-runtime-android | Apache 2.0
androidx.navigationevent | navigationevent, navigationevent-android, navigationevent-compose, navigationevent-compose-android | Apache 2.0
androidx.print | print | Apache 2.0
androidx.profileinstaller | profileinstaller | Apache 2.0
androidx.savedstate | savedstate, savedstate-android, savedstate-compose, savedstate-compose-android, savedstate-ktx | Apache 2.0
androidx.startup | startup-runtime | Apache 2.0
androidx.tracing | tracing, tracing-android, tracing-ktx | Apache 2.0
androidx.transition | transition | Apache 2.0
androidx.versionedparcelable | versionedparcelable | Apache 2.0
androidx.window | window, window-core, window-core-android | Apache 2.0
com.google.auto.value | auto-value-annotations | Apache 2.0
com.google.code.findbugs | jsr305 | Apache 2.0
com.google.dagger | dagger | Apache 2.0
com.google.errorprone | error_prone_annotations | Apache 2.0
com.google.guava | failureaccess, guava, listenablefuture | Apache 2.0
com.google.zxing | core | Apache 2.0
jakarta.inject | jakarta.inject-api | Apache 2.0
javax.inject | javax.inject | Apache 2.0
junit | junit | EPL 1.0
org.checkerframework | checker-qual | MIT
org.hamcrest | hamcrest-core | BSD 3-Clause
org.jetbrains | annotations | Apache 2.0
org.jetbrains.kotlin | kotlin-stdlib | Apache 2.0
org.jetbrains.kotlinx | atomicfu, atomicfu-jvm, kotlinx-coroutines-android, kotlinx-coroutines-bom, kotlinx-coroutines-core, kotlinx-coroutines-core-jvm, kotlinx-coroutines-guava, kotlinx-serialization-bom, kotlinx-serialization-core, kotlinx-serialization-core-jvm | Apache 2.0
org.json | json | Public domain
org.jspecify | jspecify | Apache 2.0
