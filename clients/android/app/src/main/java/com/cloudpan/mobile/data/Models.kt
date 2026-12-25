package com.cloudpan.mobile.data

import org.json.JSONArray
import org.json.JSONObject

data class User(val id: Long, val username: String, val nickname: String, val role: String) {
    val displayName: String get() = nickname.ifBlank { username }
    val isAdmin: Boolean get() = role == "admin"
    companion object {
        fun from(o: JSONObject?) = User(
            o?.optLong("id") ?: 0, o?.optString("username") ?: "",
            o?.optString("nickname") ?: "", o?.optString("role") ?: "user"
        )
    }
}

data class SiteInfo(val siteName: String, val brandLogo: String, val guestLogin: Boolean, val announcement: String) {
    companion object {
        fun from(o: JSONObject?) = SiteInfo(
            o?.optString("siteName").orEmpty().ifBlank { "CloudPan" },
            o?.optString("brandLogo").orEmpty(), o?.optBoolean("guestLogin") ?: false,
            o?.optString("announcement").orEmpty()
        )
    }
}

data class Policy(
    val id: Long, val name: String, val letter: String, val type: String,
    val usedBytes: Long = 0, val quotaBytes: Long = 0, val totalBytes: Long = 0,
    val uploadCapable: Boolean = true
) {
    companion object {
        fun from(o: JSONObject) = Policy(
            o.optLong("id"), o.optString("name"), o.optString("letter"), o.optString("type"),
            if (o.has("usageBytes")) o.optLong("usageBytes") else o.optLong("usedBytes"), o.optLong("quotaBytes"), o.optLong("totalBytes"),
            if (o.has("uploadCapable")) o.optBoolean("uploadCapable") else true
        )
    }
}

data class FileItem(
    val name: String, val isDir: Boolean, val size: Long, val modTime: Long, val ext: String, val path: String
) {
    val extLower: String get() = ext.ifBlank { name.substringAfterLast('.', "") }.lowercase()
    companion object {
        fun from(o: JSONObject) = FileItem(
            o.optString("name"), o.optBoolean("isDir"), o.optLong("size"), o.optLong("modTime"),
            o.optString("ext"), o.optString("path")
        )
    }
}

data class PackageManifest(
    val schemaVersion: Int = 1, val id: String = "", val name: String = "", val summary: String = "",
    val version: String = "", val runtime: String = "web", val entry: String = "index.html",
    val mobileEntry: String = "", val devices: List<String> = listOf("desktop"),
    val icon: String = "", val featureKey: String = "", val privileged: Boolean = false,
    val permissions: List<String> = emptyList()
) {
    val supportsMobile: Boolean get() = devices.contains("mobile")
    val displayName: String get() = name.ifBlank { id }
    companion object {
        fun from(o: JSONObject?): PackageManifest {
            if (o == null) return PackageManifest()
            val ds = o.optJSONArray("devices")
            val devices = mutableListOf<String>()
            if (ds != null) for (i in 0 until ds.length()) ds.optString(i).takeIf { it == "desktop" || it == "mobile" }?.let { if (!devices.contains(it)) devices.add(it) }
            if (devices.isEmpty()) devices.add("desktop")
            val perms = o.optJSONArray("permissions")
            val pl = mutableListOf<String>()
            if (perms != null) for (i in 0 until perms.length()) pl.add(perms.optString(i))
            return PackageManifest(
                o.optInt("schemaVersion", 1), o.optString("id"), o.optString("name"), o.optString("summary"),
                o.optString("version"), o.optString("runtime", "web"), o.optString("entry", "index.html"),
                o.optString("mobileEntry"), devices, o.optString("icon"), o.optString("featureKey"),
                o.optBoolean("privileged"), pl
            )
        }
    }
}

data class InstalledPackage(val appId: String, val version: String, val enabled: Boolean, val manifest: PackageManifest) {
    companion object {
        fun from(o: JSONObject): InstalledPackage {
            val m = PackageManifest.from(o.optJSONObject("manifest"))
            return InstalledPackage(o.optString("appId").ifBlank { m.id }, o.optString("version").ifBlank { m.version }, o.optBoolean("enabled"), m)
        }
    }
}

data class CatalogRow(
    val entry: PackageManifest, val installed: Boolean, val installedVersion: String,
    val enabled: Boolean, val updateAvailable: Boolean, val size: Long = 0
) {
    companion object {
        fun from(o: JSONObject): CatalogRow {
            val m = PackageManifest.from(o.optJSONObject("entry"))
            return CatalogRow(m, o.optBoolean("installed"), o.optString("installedVersion"), o.optBoolean("enabled"),
                o.optBoolean("updateAvailable"), o.optJSONObject("entry")?.optLong("size") ?: 0)
        }
    }
}

data class PluginSession(val sid: String, val expiresAt: String, val version: String, val manifest: PackageManifest)

data class AppEntry(val id: String, val name: String, val icon: String, val kind: String = "core", val summary: String = "") {
    val isCore: Boolean get() = kind == "core"
}

data class PagedResult<T>(val total: Int, val items: List<T>)
