package dev.chaindesk.android.ui

import dev.chaindesk.android.session.SessionPhase
import dev.chaindesk.android.session.SessionState

object SessionLabels {
    fun title(state: SessionState): String = when (state.phase) {
        SessionPhase.Unconfigured -> "尚未完成配置"
        SessionPhase.Ready -> "就绪 · 可一键连接"
        SessionPhase.Connecting -> "正在建立加密隧道"
        SessionPhase.Probing -> "正在执行连通性预检"
        SessionPhase.Connected -> "双核隧道运行中"
        SessionPhase.Degraded -> "链路需要恢复"
        SessionPhase.Disconnecting -> "正在安全断开"
        SessionPhase.Disconnected -> "已断开连接"
        SessionPhase.RecoveryRequired -> "连接未完成"
    }

    fun detail(state: SessionState, singleHop: Boolean = false): String = when (state.phase) {
        SessionPhase.Unconfigured -> if (singleHop) {
            "请先在“配置”或“全能”页面导入订阅或粘贴分享链，并选择一个可用节点。"
        } else {
            "导入订阅并配置固定 SOCKS5 出口（或切换为单跳直连模式），即可启动连接。"
        }
        SessionPhase.Ready -> if (singleHop) {
            "连接后将自动调度双核引擎完成真连接可达性检查，并实时观察出口 IPv4。"
        } else {
            "连接后将验证前置节点至固定出口的整链 HTTPS 可达性，并单独观察出口 IPv4。"
        }
        SessionPhase.Connecting -> if (singleHop) {
            "正在拉起双核代理引擎与本地 TUN 网络栈，可随时取消。"
        } else {
            "正在建立前置与固定出口级联链路，可随时取消。"
        }
        SessionPhase.Probing -> "VPN 已接管流量；正在验证加密链路 HTTPS 可达性。"
        SessionPhase.Connected -> "加密链路 HTTPS 预检已通过，出口 IPv4 实时观测结果见下方。"
        SessionPhase.Degraded -> if (state.tunCaptured) "VPN 仍接管流量以防泄漏；可在线切换节点或断开重连。" else "当前链路不可用，请检查配置后重试。"
        SessionPhase.Disconnecting -> "正在停止双核进程并释放系统 VPN 接口，请稍候。"
        SessionPhase.Disconnected -> "VPN 已释放接管，可随时切换节点、修改模式或重新连接。"
        SessionPhase.RecoveryRequired -> if (state.tunCaptured) "VPN 仍保持保护状态，请切换可用节点或断开后重试。" else "本次连接未完成，请查看下方诊断提示并重试。"
    }

    fun code(value: String): String = value.takeIf { it.matches(Regex("[A-Z][A-Z0-9_]{0,63}")) } ?: "UNKNOWN_ERROR"

    fun error(code: String): String = when (code) {
        "NO_VALID_FRONT" -> "没有可用节点，请先导入有效订阅或解除节点排除。"
        "EXIT_ADDRESS_INVALID" -> "链式模式下请输入有效的出口 IPv4 或域名（若无需固定出口可切换为单跳直连）。"
        "EXIT_PORT_INVALID" -> "出口端口应为 1 至 65535 的整数。"
        "EXIT_AUTH_INVALID" -> "用户名和密码必须同时填写，各为 1 至 255 个 UTF-8 字节。"
        "CREDENTIALS_REQUIRED" -> "此出口需要认证，请重新填写用户名和密码并保存。"
        "EXPECTED_IP_INVALID" -> "预期出口地址必须是有效的 IPv4。"
        "IP_MISMATCH" -> "观察到的出口 IPv4 与预期锁定值不符，连接已拦截。"
        "IP_INCONSISTENT" -> "出口 IPv4 来源不一致，暂不采用观察结果。"
        "IP_UNAVAILABLE" -> "暂时无法观察出口 IPv4。"
        "NETWORK_LOST" -> "底层网络已断开，等待网络恢复自愈或手动断开。"
        "VPN_DENIED", "VPN_PERMISSION_DENIED" -> "VPN 系统授权未通过，请再次点击连接并确认授权。"
        "NOTIFICATION_REQUIRED" -> "请允许通知权限，以便查看常驻 VPN 状态与快捷断开操作。"
        "EDIT_REQUIRES_DISCONNECT" -> "请先断开当前 VPN 会话，再修改配置。"
        "SUBSCRIPTION_TOO_LARGE", "DOWNLOAD_TOO_LARGE" -> "订阅超过 10 MiB 或节点数量限制。"
        "SUBSCRIPTION_UNSUPPORTED" -> "未识别到有效节点，请检查粘贴的订阅链接、YAML 或分享 URI。"
        "FILE_READ_FAILED" -> "无法读取所选文件，请重新选择。"
        "DOWNLOAD_URL_INVALID" -> "请输入有效的 HTTPS 订阅链接。"
        "DOWNLOAD_AUTH_FAILED" -> "订阅服务器拒绝认证，请检查链接令牌是否有效。"
        "DOWNLOAD_TLS_FAILED" -> "订阅服务器 TLS 证书验证失败。"
        "DOWNLOAD_TIMEOUT" -> "订阅下载超时，请重试。"
        "DOWNLOAD_CANCELED" -> "订阅下载已取消。"
        "DOWNLOAD_REDIRECT_LIMIT", "DOWNLOAD_REDIRECT_INVALID" -> "订阅重定向不符合安全要求。"
        "DOWNLOAD_ENCODING_INVALID", "DOWNLOAD_PROTOCOL_FAILED", "DOWNLOAD_HTTP_FAILED", "DOWNLOAD_FAILED" -> "订阅拉取失败，已安全保留上次可用配置。"
        "RULE_RESOURCE_UNAVAILABLE" -> "随包分流规则不可用，暂无法启用国内直连预设。"
        "RULE_PRESET_INVALID" -> "请选择支持的路由分流预设。"
        "PROFILE_CORRUPT", "PROFILE_READ_FAILED" -> "无法读取本地加密配置，可清除配置后重新导入。"
        "PROFILE_KEY_MISSING", "PROFILE_KEY_INVALID" -> "本地硬件密钥不可用，可清除配置后重新导入。"
        "PROFILE_UNSUPPORTED_VERSION" -> "本地配置版本不兼容，请清除后重新导入。"
        "PROFILE_SAVE_FAILED" -> "配置保存失败，上次配置未被替换。"
        "PROFILE_WRITE_FAILED" -> "配置提交未完成，请断开并重新检查配置。"
        "PROFILE_CLEAR_FAILED" -> "清除配置失败，请重试。"
        "PROFILE_INVALID", "PROFILE_TOO_LARGE" -> "配置内容无效或超过限制，请检查表单。"
        "PROBE_TLS_FAILED" -> "链路 HTTPS 证书验证失败。"
        "PROBE_TIMEOUT" -> "链路连通性验证超时，请尝试测速并切换其他节点。"
        "PROBE_REDIRECT", "PROBE_HTTP_STATUS" -> "链路 HTTPS 响应异常，可能存在认证门户拦截。"
        "PROBE_CANCELED" -> "链路验证已取消。"
        "PROBE_UNAVAILABLE" -> "链路 HTTPS 可达性验证失败，请检查节点状态。"
        "CORE_LOAD_FAILED" -> "原生双核引擎加载失败，请检查安装包架构兼容性。"
        "CORE_RESPONSE_INVALID", "CORE_SESSION_STALE", "CHAIN_COMPILE_FAILED" -> "内核编译或会话响应未完成，请断开后重试。"
        "FRONT_ENDPOINT_INVALID" -> "节点地址或端口无效"
        "FRONT_CHAIN_UNSUPPORTED" -> "节点包含不支持的嵌套链路设置"
        "FRONT_FIELD_INVALID" -> "节点字段类型无效"
        "FRONT_TLS_INSECURE" -> "节点允许跳过 TLS 证书验证（已安全拦截）"
        "FRONT_TRANSPORT_UNSUPPORTED" -> "节点传输方式不受支持"
        "FRONT_CIPHER_UNSUPPORTED" -> "节点加密算法不受支持"
        "FRONT_AUTH_INVALID" -> "节点认证参数无效"
        "FRONT_PROTOCOL_UNSUPPORTED" -> "节点协议不在受支持范围"
        "DIAGNOSTICS_CHANGED" -> "运行状态已变化，请重新生成诊断预览后再导出。"
        "DIAGNOSTICS_EXPORT_FAILED" -> "诊断报告导出失败，请重新选择保存位置。"
        else -> "操作未完成，请检查配置或断开后重试。"
    }
}
