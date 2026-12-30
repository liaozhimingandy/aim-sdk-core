package im.aim.sdk

import android.app.Activity
import android.app.Application
import android.os.Bundle
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.ProcessLifecycleOwner
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/**
 * Android 生命周期：应用前后台 + Activity 销毁 + 音频焦点协同。
 *
 * 约定：
 *   - 应用退后台/回前台通知 SDK 调整心跳策略（前台 120s，后台自适应拉长）；
 *   - 进入后台关闭摄像头（隐私），回前台按业务开关恢复；
 *   - Activity 销毁不释放 Client（Client 归 ViewModel/Application 持有）；
 *   - Client close 时一定停用媒体与音频焦点（见 AIMMediaEngine.abandonAudioFocus）。
 */
class AIMLifecycle(private val application: Application) {

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private var client: AIMClient? = null
    private var cameraWasOn = false
    private var appObserver: DefaultLifecycleObserver? = null

    fun install(client: AIMClient) {
        this.client = client
        val observer = object : DefaultLifecycleObserver {
            override fun onStop(owner: LifecycleOwner) {
                // 先通知 SDK 进入后台（触发心跳自适应与服务端状态同步），再处理媒体；
                // 即使没有挂载 LiveKit 引擎也必须送达前后台状态。
                scope.launch { runCatching { client.setBackgroundStatus(true) } }
                val hasRoom = client.mediaEngineOrNull() != null
                if (!hasRoom) return
                cameraWasOn = true
                scope.launch { runCatching { client.media.camera(false) } }
            }

            override fun onStart(owner: LifecycleOwner) {
                scope.launch { runCatching { client.setBackgroundStatus(false) } }
                if (!cameraWasOn) return
                cameraWasOn = false
                scope.launch { runCatching { client.media.camera(true) } }
            }
        }
        appObserver = observer
        ProcessLifecycleOwner.get().lifecycle.addObserver(observer)
        application.registerActivityLifecycleCallbacks(object : Application.ActivityLifecycleCallbacks {
            override fun onActivityDestroyed(activity: Activity) {
                // Activity 销毁后不保留任何指向它的引用；媒体归 Client 所有。
            }
            override fun onActivityCreated(activity: Activity, savedInstanceState: Bundle?) {}
            override fun onActivityStarted(activity: Activity) {}
            override fun onActivityResumed(activity: Activity) {}
            override fun onActivityPaused(activity: Activity) {}
            override fun onActivityStopped(activity: Activity) {}
            override fun onActivitySaveInstanceState(activity: Activity, outState: Bundle) {}
        })
    }

    fun uninstall() {
        appObserver?.let { ProcessLifecycleOwner.get().lifecycle.removeObserver(it) }
        appObserver = null
        client = null
    }
}
