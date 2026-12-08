package dev.kalenda.core.storage

import android.content.Context
import androidx.datastore.core.DataStore
import androidx.datastore.preferences.core.Preferences
import androidx.datastore.preferences.core.edit
import androidx.datastore.preferences.core.longPreferencesKey
import androidx.datastore.preferences.core.stringPreferencesKey
import androidx.datastore.preferences.preferencesDataStore
import androidx.room.*
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map

@Entity(tableName = "offline_downloads")
data class OfflineDownloadEntity(
    @PrimaryKey val mediaId: String,
    val title: String,
    val localFilePath: String,
    val qualityLabel: String, // "Original (Direct)" or "10 Mbit/s Transcode"
    val fileSizeBytes: Long,
    val downloadedBytes: Long,
    val status: String, // QUEUED | DOWNLOADING | COMPLETED | FAILED
    val createdAtMs: Long = System.currentTimeMillis()
)

@Dao
interface OfflineDownloadDao {
    @Query("SELECT * FROM offline_downloads ORDER BY createdAtMs DESC")
    fun observeDownloads(): Flow<List<OfflineDownloadEntity>>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun upsert(item: OfflineDownloadEntity)

    @Query("DELETE FROM offline_downloads WHERE mediaId = :mediaId")
    suspend fun deleteByMediaId(mediaId: String)
}

@Database(entities = [OfflineDownloadEntity::class], version = 1, exportSchema = false)
abstract class KalendaDatabase : RoomDatabase() {
    abstract fun offlineDownloadDao(): OfflineDownloadDao

    companion object {
        fun build(context: Context): KalendaDatabase =
            Room.databaseBuilder(context, KalendaDatabase::class.java, "kalenda_offline.db")
                .fallbackToDestructiveMigration()
                .build()
    }
}

private val Context.kalendaDataStore: DataStore<Preferences> by preferencesDataStore(name = "kalenda_prefs")

data class StoredSession(
    val serverUrl: String = "http://192.168.1.10:8096",
    val accessToken: String = "",
    val refreshToken: String = "",
    val username: String = "admin",
    val activeProfileId: String = ""
)

class KalendaPreferences(private val context: Context) {
    private object Keys {
        val SERVER_URL = stringPreferencesKey("server_url")
        val MAX_BITRATE_BPS = longPreferencesKey("max_bitrate_bps")
        val ACTIVE_PROFILE_ID = stringPreferencesKey("active_profile_id")
        val ACCESS_TOKEN = stringPreferencesKey("access_token")
        val REFRESH_TOKEN = stringPreferencesKey("refresh_token")
        val USERNAME = stringPreferencesKey("username")
    }

    val serverUrl: Flow<String> = context.kalendaDataStore.data.map {
        it[Keys.SERVER_URL] ?: "http://192.168.1.10:8096"
    }

    val maxBitrateBps: Flow<Long> = context.kalendaDataStore.data.map {
        it[Keys.MAX_BITRATE_BPS] ?: 10_000_000L // Default 10 Mbit/s mobile cap
    }

    val session: Flow<StoredSession> = context.kalendaDataStore.data.map {
        StoredSession(
            serverUrl = it[Keys.SERVER_URL] ?: "http://192.168.1.10:8096",
            accessToken = it[Keys.ACCESS_TOKEN] ?: "",
            refreshToken = it[Keys.REFRESH_TOKEN] ?: "",
            username = it[Keys.USERNAME] ?: "admin",
            activeProfileId = it[Keys.ACTIVE_PROFILE_ID] ?: ""
        )
    }

    suspend fun saveSession(
        serverUrl: String,
        accessToken: String,
        refreshToken: String,
        username: String,
        activeProfileId: String
    ) {
        context.kalendaDataStore.edit {
            it[Keys.SERVER_URL] = serverUrl.trim()
            it[Keys.ACCESS_TOKEN] = accessToken
            it[Keys.REFRESH_TOKEN] = refreshToken
            it[Keys.USERNAME] = username.trim()
            it[Keys.ACTIVE_PROFILE_ID] = activeProfileId
        }
    }

    suspend fun clearTokens() {
        context.kalendaDataStore.edit {
            it[Keys.ACCESS_TOKEN] = ""
            it[Keys.REFRESH_TOKEN] = ""
        }
    }

    suspend fun setServerUrl(url: String) {
        context.kalendaDataStore.edit { it[Keys.SERVER_URL] = url.trim() }
    }

    suspend fun setMaxBitrateBps(bps: Long) {
        context.kalendaDataStore.edit { it[Keys.MAX_BITRATE_BPS] = bps }
    }

    suspend fun setActiveProfileId(id: String) {
        context.kalendaDataStore.edit { it[Keys.ACTIVE_PROFILE_ID] = id }
    }
}
