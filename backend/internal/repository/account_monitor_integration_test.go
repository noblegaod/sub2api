//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestAccountMonitorStats(t *testing.T) {
	ctx := context.Background()
	name := uuid.NewString()
	a := mustCreateAccount(t, integrationEntClient, &service.Account{Name: name})
	user := mustCreateUser(t, integrationEntClient, &service.User{Email: name + "@example.invalid"})
	key := mustCreateApiKey(t, integrationEntClient, &service.APIKey{UserID: user.ID})
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO usage_logs(account_id,user_id,api_key_id,request_id,model,stream,output_tokens,duration_ms,first_token_ms,created_at,image_count,image_output_tokens,billing_mode)
 SELECT $1,$2,$3,$4::text||n,'test',n<>2,10,2000,n*10,now()-n*interval '1 second',CASE WHEN n=1 THEN NULL ELSE 0 END,0,NULL
 FROM generate_series(1,151) n`, a.ID, user.ID, key.ID, name)
	require.NoError(t, err)
	// 较新的图片或视频请求不能挤掉首字耗时统计里的文本样本。
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO usage_logs(account_id,user_id,api_key_id,request_id,model,stream,output_tokens,duration_ms,first_token_ms,created_at,image_count,image_output_tokens,billing_mode,image_size)
 SELECT $1,$2,$3,$4::text||suffix,'test',true,10,2000,800,now(),images,image_tokens,mode,CASE WHEN images>0 THEN '1K' END
 FROM (VALUES ('-img',1,0,'token'),('-tokens',0,10,'token'),('-video',0,0,'video')) v(suffix,images,image_tokens,mode)`, a.ID, user.ID, key.ID, name)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO ops_error_logs(account_id,user_id,model,error_owner,error_phase,error_type,status_code,upstream_status_code,error_message,created_at)
 VALUES ($1,$2,'m','provider','upstream','upstream_error',200,503,'Recovered upstream error 503: currently overloaded',now()),
 ($1,$2,'m','provider','upstream','transport_error',200,503,'reset',now()),
 ($1,$2,'m','provider','upstream','upstream_error',503,503,'overloaded',now()-interval '25 hours'),
 ($1,$2,'m','platform','request','rate_limit_error',429,NULL,'api_key_queue_timeout',now())`, a.ID, user.ID)
	require.NoError(t, err)
	var plan int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO scheduled_test_plans(account_id,model_id,pelican_config,updated_at) VALUES($1,'m','{"quality":{},"model_ids":["m","m2"],"test_channel":"openai","rule_name":"health"}',now()-interval '1 day') RETURNING id`, a.ID).Scan(&plan))
	_, err = integrationDB.ExecContext(ctx, `INSERT INTO scheduled_test_results(plan_id,status,quality_round_id,quality_action,quality_judgment,error_message,pelican_config)
 VALUES ($1,'success','a','observe','{"verdict":"correct"}','','{}'),
 ($1,'failed','b','observe','{"verdict":"incorrect"}','answer_mismatch','{}'),
 ($1,'failed','c','observe','{"verdict":"incorrect"}','answer_mismatch','{"question_kind":"random_reasoning"}'),
 ($1,'failed','d','observe','{}','rate limit','{"quality_http_status":429}'),
 ($1,'success','e','observe','{"verdict":"correct"}','','{"parallel_count":2}'),
 ($1,'failed','f','observe','{}','timeout','{}'),
 ($1,'success','g','observe','{"verdict":"correct"}','','{"model_ids":["m","m2"],"model_id":"m"}'),
 ($1,'success','g','observe','{"verdict":"correct"}','','{"model_ids":["m","m2"],"model_id":"m"}'),
 ($1,'success','h','observe','{"verdict":"correct"}','','{"model_ids":["m","m2"],"model_id":"m"}'),
 ($1,'success','h','observe','{"verdict":"correct"}','','{"model_ids":["m","m2"],"model_id":"m2"}')`, plan)
	require.NoError(t, err)
	row := &service.MonitorAccount{ID: a.ID}
	events, err := NewAccountMonitorRepository(integrationDB).ReadMonitorStats(ctx, []int64{a.ID}, map[int64]*service.MonitorAccount{a.ID: row}, time.Now().Add(time.Second))
	require.NoError(t, err)
	require.NotNil(t, row.Activity)
	require.Nil(t, row.Activity.Sessions)
	require.Positive(t, row.Activity.RPM)
	require.Equal(t, [3]int{2, 14, 149}, row.Samples)
	require.Equal(t, 20.0, *row.FirstToken[0])
	require.Equal(t, []service.Monitor503{{AccountID: a.ID, UserID: user.ID, Model: "m", Overloaded: 1, Other: 1, Recovered: 1}}, events)
	require.Len(t, row.Rules, 1)
	require.Equal(t, []string{"m", "m2"}, row.Rules[0].Models)
	require.Equal(t, "health", row.Rules[0].Name)
	require.Equal(t, "openai", row.Rules[0].Channel)
	var statuses []string
	for _, round := range row.Rules[0].Rounds {
		statuses = append(statuses, round.Status)
	}
	require.Equal(t, []string{"normal", "unknown", "error", "unknown", "limited", "unknown", "degraded", "normal"}, statuses)
}

func TestAccountMonitorActivityWindows(t *testing.T) {
	ctx := context.Background()
	account := mustCreateAccount(t, integrationEntClient, &service.Account{Name: uuid.NewString(), Platform: service.PlatformOpenAI})
	at := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 2; i++ {
		u := mustCreateUser(t, integrationEntClient, &service.User{Email: uuid.NewString() + "@example.invalid"})
		k := mustCreateApiKey(t, integrationEntClient, &service.APIKey{UserID: u.ID})
		_, err := integrationDB.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,model,request_id,session_id,created_at)
    SELECT $1,$2,$3,'demo',$4::text||n,sid,$5::timestamptz-n*interval '1 second'
    FROM (VALUES (5,'same'),(10,'same'),(35,NULL),(130,'another'),(301,'old'),(-1,'future')) v(n,sid)`,
			u.ID, k.ID, account.ID, uuid.NewString(), at)
		require.NoError(t, err)
	}
	row := &service.MonitorAccount{ID: account.ID}
	_, err := integrationDB.ExecContext(ctx, `INSERT INTO user_session_turns
 (id,started_at,ended_at,user_id,api_key_id,account_id,model,endpoint,ip,client,transport,outcome,status,compact,dispatches,cpr)
 SELECT gen_random_uuid(),$2::timestamptz-age*interval '1 second',$2::timestamptz-age*interval '1 second'+interval '1 second',
  1,1,$1,'demo','/v1/responses','','API','http',outcome,status,false,'[]',false FROM (VALUES
 (10,'success',200),(340,'success',200),(500,'failed',503),(590,'incomplete',200),
 (30,'cancelled',499),(40,'limited',429),(50,'queue_timeout',429),(60,'rejected',400),(601,'failed',500),(-5,'failed',500)
 ) f(age,outcome,status)`, account.ID, at)
	require.NoError(t, err)
	_, err = NewAccountMonitorRepository(integrationDB).ReadMonitorStats(ctx, []int64{account.ID}, map[int64]*service.MonitorAccount{account.ID: row}, at)
	require.NoError(t, err)
	require.NotNil(t, row.Health)
	require.Equal(t, 4, row.Health.Samples)
	require.Equal(t, 2, row.Health.Failures)
	require.Equal(t, 50, row.Health.Score)
	require.NotNil(t, row.Activity)
	require.Equal(t, 6, row.Activity.RPM)
	require.NotNil(t, row.Activity.Sessions)
	require.Equal(t, 4, *row.Activity.Sessions)
}
