package dev.margbug.mydouyin.tv.ui.phone

import android.content.ContentResolver
import android.net.Uri
import android.provider.DocumentsContract

data class ScannedLocalFile(val uri: String, val title: String, val displayName: String)

private val SCAN_MEDIA_EXTS = setOf(
    "mp4", "mkv", "mov", "avi", "webm", "m4v", "ts",
    "mp3", "flac", "wav", "aac", "m4a", "ogg",
    "jpg", "jpeg", "png", "webp", "gif",
    "srt", "ass", "vtt",
)

/** Recursively walks a SAF document tree using DocumentsContract; max 2000 files. */
fun scanDocumentTree(resolver: ContentResolver, treeUri: Uri): List<ScannedLocalFile> {
    val out = ArrayList<ScannedLocalFile>()
    val rootId = DocumentsContract.getTreeDocumentId(treeUri)
    fun walk(parentId: String) {
        if (out.size >= 2000) return
        val children = DocumentsContract.buildChildDocumentsUriUsingTree(treeUri, parentId)
        resolver.query(
            children,
            arrayOf(
                DocumentsContract.Document.COLUMN_DOCUMENT_ID,
                DocumentsContract.Document.COLUMN_DISPLAY_NAME,
                DocumentsContract.Document.COLUMN_MIME_TYPE,
            ),
            null, null, null,
        )?.use { cursor ->
            while (cursor.moveToNext() && out.size < 2000) {
                val id = cursor.getString(0) ?: continue
                val name = cursor.getString(1) ?: continue
                val mime = cursor.getString(2).orEmpty()
                if (mime == DocumentsContract.Document.MIME_TYPE_DIR) {
                    if (!name.startsWith(".")) walk(id)
                    continue
                }
                if (name.startsWith(".")) continue
                val ext = name.substringAfterLast('.', "").lowercase()
                if (ext !in SCAN_MEDIA_EXTS) continue
                val docUri = DocumentsContract.buildDocumentUriUsingTree(treeUri, id)
                out += ScannedLocalFile(
                    uri = docUri.toString(),
                    title = name.removeSuffix(".$ext").ifBlank { name },
                    displayName = name,
                )
            }
        }
    }
    walk(rootId)
    return out
}
