import Foundation
import SQLite3
import Testing
@testable import PosternKit

struct LegacyPreferencesTests {
    @Test func appLockAndWatchComeAlong() throws {
        let file = FileManager.default.temporaryDirectory.appending(path: UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: file) }
        var db: OpaquePointer?
        try #require(sqlite3_open(file.path, &db) == SQLITE_OK)
        let sql = """
        CREATE TABLE storage (key TEXT PRIMARY KEY, value TEXT);
        INSERT INTO storage VALUES ('mailclient.prefs.v1', '{"appLock":true,"pushAsked":false,"watchDeviceId":"dev_1","collapsed":{}}');
        """
        try #require(sqlite3_exec(db, sql, nil, nil, nil) == SQLITE_OK)
        sqlite3_close(db)

        let suite = "legacy-\(UUID().uuidString)"
        let defaults = try #require(UserDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        LegacyMobile.takePreferences(from: file, into: defaults)

        #expect(defaults.bool(forKey: "appLock"))
        #expect(defaults.object(forKey: "pushAsked") == nil)
        #expect(defaults.string(forKey: "watchDeviceId") == "dev_1")
    }
}
