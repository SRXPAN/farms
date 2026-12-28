package db

import "testing"

func TestProducerMoney(t *testing.T) {
	f := newProducerFarm(t)
	ctx := t.Context()
	month := f.start.Format("2006-01")
	if _, err := f.ProducerMoney(ctx, f.brand, month, "EUR", f.start); err == nil {
		t.Fatal("mixed currency")
	}
	f.exec("INSERT INTO account_rates VALUES('one',?,1,1)", month)
	f.exec("UPDATE variants SET qc_status='PASSED' WHERE id='shared'")
	f.exec("UPDATE publications SET tracker_origin='src',redirect_slug='xx' WHERE id='first'")
	f.exec("INSERT INTO tracker_cursor(origin,seq,synced_at,incomplete) VALUES('src',5,?,0)", FormatTime(f.start))
	f.exec(`INSERT INTO llm_usage(id,at,model,local,cost_micro,success,variant_id) VALUES(88,?1,'x',0,10,1,'shared'),(89,?1,'x',0,11,1,NULL)`, FormatTime(f.start))
	f.exec("INSERT INTO usage_share VALUES(88,'one',10),(89,'one',11)")
	read := func() ProducerAccount {
		t.Helper()
		report, err := f.ProducerMoney(ctx, f.brand, month, "USD", f.start)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range report.Accounts {
			if a.ID == "one" {
				return a
			}
		}
		t.Fatal("missing channel")
		return ProducerAccount{}
	}
	a := read()
	if len(a.Videos) != 1 || a.Direct != 10 || a.Shared != 20011 || a.Videos[0].Profit == nil || *a.Videos[0].Profit != -20021 {
		t.Fatal(a)
	}
	f.exec(`INSERT INTO tracker_events(origin,seq,slug,kind,click_id,tx_id,amount_cents,occurred_at,status) VALUES
 ('src',1,'xx','click','','clk',0,?1,'approved'),('src',2,'xx','conversion','clk','sale',100,?1,'paid'),
 ('src',3,'xx','refund','clk','sale',100,?1,'refund'),('src',4,'xx','conversion','clk','hold',50,?1,'pending')`, FormatTime(f.start))
	a = read()
	if a.Confirmed != 100 || a.Refunds != 100 || a.Pending != 50 || *a.Videos[0].Profit != -20021 {
		t.Fatal(a)
	}
	f.exec("INSERT INTO platform_revenue VALUES('one','payout',?,100)", month)
	if read().Videos[0].Profit != nil {
		t.Fatal("unattributed payout")
	}
}

func TestProducerQuotaGuard(t *testing.T) {
	ch := AllocationChannel{AccountID: "one", BrandActive: true, AccountStatus: "ACTIVE", HealthStatus: "HEALTHY", DailyLimit: 2}
	for i := range 5 {
		c := ch
		switch i {
		case 0:
			c.CampaignActive = true
		case 1:
			c.AccountStatus = "WARMING_UP"
		case 2:
			c.AllocationMode = "manual"
		case 3:
			c.HealthStatus = "PAUSED"
		case 4:
			c.Guarded = true
		}
		out := ProducerEconomy{Accounts: []ProducerAccount{{ID: "one"}}}
		out.Compare(AllocationPlan{Channels: []AllocationChannel{c}, Decisions: []AllocationDecision{{AccountID: "one", NewLimit: 8}}})
		if out.Accounts[0].Proposed != 2 {
			t.Fatal(c)
		}
	}
}
