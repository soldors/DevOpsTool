package homemon

import (
	"context"
	"errors"
	"opstool/internal/core"
	"strconv"
	"time"
)

// Aggregate inside the server. Never fetch statement text or bind parameters.
const msSQL = `WITH g AS (
SELECT ISNULL(s.program_name,'-') app,ISNULL(s.host_name,'-') host,COUNT(*) n,
COUNT(r.session_id) busy, SUM(CASE WHEN r.blocked=1 THEN 1 ELSE 0 END) blocked,
ISNULL(MAX(r.ms),0) elapsed
FROM sys.dm_exec_sessions s LEFT JOIN
(SELECT session_id,MAX(total_elapsed_time) ms, MAX(CASE WHEN blocking_session_id<>0 THEN 1 ELSE 0 END) blocked FROM sys.dm_exec_requests GROUP BY session_id) r ON s.session_id=r.session_id
WHERE s.is_user_process=1 AND s.session_id<>@@SPID GROUP BY s.program_name,s.host_name)
SELECT TOP (64) app,host,n,busy,blocked,elapsed,SUM(n) OVER(),SUM(busy) OVER(),SUM(blocked) OVER(),
ISNULL((SELECT MAX(cntr_value) FROM sys.dm_os_performance_counters WHERE counter_name='Batch Requests/sec' AND object_name LIKE '%:SQL Statistics'),-1)
FROM g ORDER BY blocked DESC,busy DESC,elapsed DESC,n DESC`
const oracleSQL = `SELECT * FROM (SELECT NVL(program,'-'),NVL(machine,'-'),COUNT(*),
SUM(CASE WHEN status='ACTIVE' THEN 1 ELSE 0 END),COUNT(blocking_session),
MAX(CASE WHEN status='ACTIVE' THEN last_call_et*1000 ELSE 0 END),
SUM(COUNT(*)) OVER(), SUM(SUM(CASE WHEN status='ACTIVE' THEN 1 ELSE 0 END)) OVER(),SUM(COUNT(blocking_session)) OVER(),-1
FROM v$session WHERE type='USER' AND sid<>TO_NUMBER(SYS_CONTEXT('USERENV','SID'))
GROUP BY program,machine ORDER BY 5 DESC,4 DESC,6 DESC,3 DESC) WHERE ROWNUM<=64`
const pgSQL = `SELECT coalesce(nullif(application_name,''),'-'),coalesce(host(client_addr),'local'),count(*),
count(*) filter(where state='active'), count(*) filter(where wait_event_type='Lock'),
coalesce(max((extract(epoch from now()-query_start)*1000)::bigint) filter(where state='active'),0),
sum(count(*)) over(),sum(count(*) filter(where state='active')) over(),sum(count(*) filter(where wait_event_type='Lock')) over(),-1
FROM pg_stat_activity WHERE pid<>pg_backend_pid() AND backend_type='client backend'
GROUP BY 1,2 ORDER BY 5 DESC,4 DESC,6 DESC,3 DESC LIMIT 64`
const mySQL = `SELECT user,host,count(*),sum(command<>'Sleep'),sum(coalesce(state LIKE '%lock%',0)),max(if(command='Sleep',0,time*1000)),
sum(count(*)) over(),sum(sum(command<>'Sleep')) over(),sum(sum(coalesce(state LIKE '%lock%',0))) over(),-1
FROM information_schema.processlist WHERE id<>connection_id() GROUP BY user,host ORDER BY 5 DESC,4 DESC,6 DESC,3 DESC LIMIT 64`

type Stream func(context.Context, core.Target, string, func([]string, []string) error) error

func Database(t core.Target, stream Stream) Source {
	query := map[core.Driver]string{core.DriverMSSQL: msSQL, core.DriverOracle: oracleSQL, core.DriverPostgres: pgSQL, core.DriverMySQL: mySQL}[t.Driver]
	var prev int64 = -1
	var at time.Time
	return func(ctx context.Context) Snapshot {
		s := Empty()
		var counter int64 = -1
		if query == "" {
			s.Warning = "暂不支持此数据库"
			return s
		}
		err := stream(ctx, t, query, func(_ []string, row []string) error {
			if len(row) != 10 || len(s.Programs) >= 64 {
				return errors.New("invalid monitor row")
			}
			var n [8]int64
			for i, str := range row[2:] {
				v, err := strconv.ParseInt(str, 10, 64)
				if err != nil {
					return err
				}
				n[i] = v
			}
			s.Programs = append(s.Programs, Program{Name: row[0], Host: row[1], Sessions: int(n[0]), Active: int(n[1]), Blocked: int(n[2]), Seconds: float64(n[3]) / 1000})
			s.Sessions, s.Active, s.Blocked = int(n[4]), int(n[5]), int(n[6])
			counter = n[7]
			return nil
		})
		if err != nil {
			s = Empty()
			s.Warning = "采集失败，请检查连接、版本和监控权限"
			prev = -1
			return s
		}
		now := time.Now()
		s.Values[0], s.Values[1], s.Values[2] = float64(s.Sessions), float64(s.Active), float64(s.Blocked)
		if prev >= 0 && counter >= prev && now.After(at) {
			s.Values[3] = float64(counter-prev) / now.Sub(at).Seconds()
		}
		if t.Driver != core.DriverMSSQL {
			s.Values[3] = 0
			for _, p := range s.Programs {
				s.Values[3] = max(s.Values[3], p.Seconds)
			}
		}
		prev, at = counter, now
		return s
	}
}
