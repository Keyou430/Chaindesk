package dev.chaindesk.android.profile

import org.json.JSONObject

data class FrontNode(
    val id: String,
    val name: String,
    val protocol: String,
    val server: String,
    val port: Int,
    val rejection: String,
    val document: String,
    val engineHint: String = "both",
    val declaredInsecureTls: Boolean = false,
) {
    companion object {
        fun from(value: JSONObject) = FrontNode(
            id = value.getString("id"),
            name = value.getString("name"),
            protocol = value.getString("protocol"),
            server = value.getString("server"),
            port = value.getInt("port"),
            rejection = value.optString("rejection"),
            document = value.toString(),
            engineHint = value.optString("engineHint", "both"),
            declaredInsecureTls = value.optBoolean("declaredInsecureTls", false),
        )
    }
}
