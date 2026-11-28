package mssql

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	msdriver "github.com/microsoft/go-mssqldb"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

func openIsolatedDB(t *testing.T, ctx context.Context, target core.Target, secrets core.Secrets) *sql.DB {
	t.Helper()
	dsn, err := ConnString(target, secrets)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		t.Fatal(err)
	}
	return db
}

func sqlServerErrorNumber(err error) int {
	var serverErr msdriver.Error
	if errors.As(err, &serverErr) {
		return int(serverErr.Number)
	}
	return 0
}

func TestLiveLocalDBReadOnlyBoundariesAndCredentialRotation(t *testing.T) {
	fixture := startLocalDBFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	adminTarget := fixture.target
	adminTarget.ConnectUser = fixture.adminLogin
	adminSecrets := core.Secrets{"username": fixture.adminLogin, "password": fixture.adminPassword}
	adminDB := openIsolatedDB(t, ctx, adminTarget, adminSecrets)
	suffix := strings.TrimPrefix(fixture.name, "opstool_")
	database := "opstool_auth_" + suffix
	readerLogin := "opstool_reader_" + suffix
	writerLogin := "opstool_writer_" + suffix
	readerPassword := fixturePassword()
	writerPassword := fixturePassword()
	createdLogins := make([]string, 0, 2)
	createdDatabase := false
	var directDBs []*sql.DB
	adapter := New()
	closePools()
	t.Cleanup(func() {
		adapter.Close()
		closePools()
		for _, db := range directDBs {
			_ = db.Close()
		}
		cleanupCtx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		if createdDatabase {
			_, _ = adminDB.ExecContext(cleanupCtx, "ALTER DATABASE "+quoteIdent(database)+" SET SINGLE_USER WITH ROLLBACK IMMEDIATE")
			if _, err := adminDB.ExecContext(cleanupCtx, "DROP DATABASE "+quoteIdent(database)); err != nil {
				t.Errorf("drop isolated database %s: %v", database, err)
			} else {
				var remaining int
				if err := adminDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.databases WHERE name = @name", sql.Named("name", database)).Scan(&remaining); err != nil {
					t.Errorf("verify isolated database cleanup: %v", err)
				} else if remaining != 0 {
					t.Errorf("isolated database %s remained after cleanup", database)
				}
			}
		}
		for _, login := range createdLogins {
			if _, err := adminDB.ExecContext(cleanupCtx, "DROP LOGIN "+quoteIdent(login)); err != nil {
				t.Errorf("drop isolated login %s: %v", login, err)
				continue
			}
			var remaining int
			if err := adminDB.QueryRowContext(cleanupCtx, "SELECT COUNT(*) FROM sys.server_principals WHERE name = @name", sql.Named("name", login)).Scan(&remaining); err != nil {
				t.Errorf("verify isolated login %s cleanup: %v", login, err)
			} else if remaining != 0 {
				t.Errorf("isolated login %s remained after cleanup", login)
			}
		}
		_ = adminDB.Close()
	})

	for _, login := range []struct {
		name     string
		password string
	}{{readerLogin, readerPassword}, {writerLogin, writerPassword}} {
		query := "CREATE LOGIN " + quoteIdent(login.name) + " WITH PASSWORD = " + fixtureSQLString(login.password) + ", CHECK_POLICY = OFF"
		if _, err := adminDB.ExecContext(ctx, query); err != nil {
			t.Fatalf("create isolated login %s: %v", login.name, err)
		}
		createdLogins = append(createdLogins, login.name)
	}
	if _, err := adminDB.ExecContext(ctx, "CREATE DATABASE "+quoteIdent(database)); err != nil {
		t.Fatalf("create isolated authorization database: %v", err)
	}
	createdDatabase = true
	role := "opstool_role_" + suffix
	setup := "USE " + quoteIdent(database) + "; " +
		"CREATE TABLE [dbo].[items] ([id] int NOT NULL, [label] nvarchar(40) NOT NULL); " +
		"INSERT INTO [dbo].[items] ([id],[label]) VALUES (1,N'initial'); " +
		"CREATE USER " + quoteIdent(readerLogin) + " FOR LOGIN " + quoteIdent(readerLogin) + "; " +
		"CREATE USER " + quoteIdent(writerLogin) + " FOR LOGIN " + quoteIdent(writerLogin) + "; " +
		"CREATE ROLE " + quoteIdent(role) + "; " +
		"ALTER ROLE " + quoteIdent(role) + " ADD MEMBER " + quoteIdent(readerLogin) + "; " +
		"GRANT SELECT ON OBJECT::[dbo].[items] TO " + quoteIdent(role) + "; " +
		"GRANT SELECT, INSERT, UPDATE, DELETE ON OBJECT::[dbo].[items] TO " + quoteIdent(writerLogin) + ";"
	if _, err := adminDB.ExecContext(ctx, setup); err != nil {
		t.Fatalf("prepare isolated authorization fixture: %v", err)
	}

	readerTarget := adminTarget
	readerTarget.Database = database
	readerTarget.ConnectUser = readerLogin
	readerSecrets := core.Secrets{"username": readerLogin, "password": readerPassword}
	writerTarget := readerTarget
	writerTarget.ConnectUser = writerLogin
	writerSecrets := core.Secrets{"username": writerLogin, "password": writerPassword}
	readerDB := openIsolatedDB(t, ctx, readerTarget, readerSecrets)
	directDBs = append(directDBs, readerDB)
	writerDB := openIsolatedDB(t, ctx, writerTarget, writerSecrets)
	directDBs = append(directDBs, writerDB)

	selectSQL := "SELECT [id], [label] FROM [dbo].[items]"
	for _, target := range []struct {
		target  core.Target
		secrets core.Secrets
	}{{readerTarget, readerSecrets}, {writerTarget, writerSecrets}} {
		snapshot, err := adapter.RunQuery(ctx, target.target, target.secrets, selectSQL, 10)
		if err != nil || snapshot.ReadRows != 1 {
			t.Fatalf("isolated identity SELECT: snapshot=%+v err=%v", snapshot, err)
		}
	}
	if stats := poolSnapshot(); stats.Count != 2 || stats.Open != 2 || stats.Idle != 2 || stats.InUse != 0 {
		t.Fatalf("independent SQL identities shared or leaked pools: %+v", stats)
	}
	readerKey, _ := poolKey(readerTarget, readerSecrets)
	writerKey, _ := poolKey(writerTarget, writerSecrets)
	if readerKey == writerKey {
		t.Fatal("different SQL logins shared a pool key")
	}

	insertSQL := "INSERT INTO [dbo].[items] ([id],[label]) VALUES (2,N'blocked')"
	if err := sqltext.ValidateReadOnly(insertSQL); err == nil {
		t.Fatal("client read-only validation accepted INSERT")
	}
	if _, err := adapter.RunQuery(ctx, writerTarget, writerSecrets, insertSQL, 10); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("client write rejection for DB writer: %v", err)
	}
	if stats := poolSnapshot(); stats.Count != 2 {
		t.Fatalf("client-rejected write opened a pool: %+v", stats)
	}
	if _, err := readerDB.ExecContext(ctx, insertSQL); err == nil || sqlServerErrorNumber(err) != 229 {
		t.Fatalf("minimal reader role did not reject INSERT at server: number=%d err=%v", sqlServerErrorNumber(err), err)
	}
	tx, err := writerDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, insertSQL); err != nil {
		_ = tx.Rollback()
		t.Fatalf("isolated writer role could not INSERT: %v", err)
	}
	_ = tx.Rollback()

	poolMu.Lock()
	oldWriterDB := pools[writerKey].db
	poolMu.Unlock()
	rotatedPassword := fixturePassword()
	if _, err := adminDB.ExecContext(ctx, "ALTER LOGIN "+quoteIdent(writerLogin)+" WITH PASSWORD = "+fixtureSQLString(rotatedPassword)+", CHECK_POLICY = OFF"); err != nil {
		t.Fatalf("rotate isolated login password: %v", err)
	}
	rotatedSecrets := core.Secrets{"username": writerLogin, "password": rotatedPassword}
	if _, err := adapter.RunQuery(ctx, writerTarget, rotatedSecrets, selectSQL, 10); err != nil {
		t.Fatalf("SELECT with rotated credential: %v", err)
	}
	if err := oldWriterDB.PingContext(ctx); err == nil {
		t.Fatal("rotated credential left the old pool open")
	}
	if stats := poolSnapshot(); stats.Count != 2 || stats.Open != 2 {
		t.Fatalf("credential rotation did not retire only the old identity pool: %+v", stats)
	}

	adapter.Close()
	for _, db := range directDBs {
		_ = db.Close()
	}
	if _, err := adminDB.ExecContext(ctx, "ALTER DATABASE "+quoteIdent(database)+" SET READ_ONLY WITH ROLLBACK IMMEDIATE"); err != nil {
		t.Fatalf("set isolated database read-only: %v", err)
	}
	var updateability string
	if err := adminDB.QueryRowContext(ctx, "SELECT DATABASEPROPERTYEX(@name, 'Updateability')", sql.Named("name", database)).Scan(&updateability); err != nil || updateability != "READ_ONLY" {
		t.Fatalf("isolated database read-only state: %q err=%v", updateability, err)
	}
	var readOnlyWriterDB *sql.DB
	probeDeadline := time.Now().Add(5 * time.Second)
	for {
		candidate := openIsolatedDB(t, ctx, writerTarget, rotatedSecrets)
		directDBs = append(directDBs, candidate)
		var serverRole, ownerRole, catalogReadOnly int
		var currentUser, currentDatabase, sessionUpdateability string
		err := candidate.QueryRowContext(ctx, "SELECT CAST(IS_SRVROLEMEMBER('sysadmin') AS int), CAST(IS_ROLEMEMBER('db_owner') AS int), (SELECT CAST(is_read_only AS int) FROM sys.databases WHERE name = DB_NAME()), USER_NAME(), DB_NAME(), DATABASEPROPERTYEX(DB_NAME(), 'Updateability')").Scan(&serverRole, &ownerRole, &catalogReadOnly, &currentUser, &currentDatabase, &sessionUpdateability)
		if err == nil && serverRole == 0 && ownerRole == 0 && catalogReadOnly == 1 && currentUser == writerLogin && currentDatabase == database && sessionUpdateability == "READ_ONLY" {
			readOnlyWriterDB = candidate
			break
		}
		_ = candidate.Close()
		if time.Now().After(probeDeadline) {
			t.Fatalf("read-only probe identity/state: serverRole=%d ownerRole=%d catalogReadOnly=%d user=%s database=%s updateability=%s err=%v", serverRole, ownerRole, catalogReadOnly, currentUser, currentDatabase, sessionUpdateability, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := readOnlyWriterDB.ExecContext(ctx, insertSQL); err == nil {
		t.Fatal("server-side read-only database accepted INSERT")
	} else {
		t.Logf("server read-only INSERT rejected: SQL Server error %d", sqlServerErrorNumber(err))
	}
	adapter = New()
	if _, err := adapter.RunQuery(ctx, readerTarget, readerSecrets, selectSQL, 10); err != nil {
		t.Fatalf("SELECT on server-side read-only database: %v", err)
	}
	t.Logf("LocalDB %s: client guard, minimal role, independent identities, live password rotation and server read-only boundary passed", fixture.name)
}
