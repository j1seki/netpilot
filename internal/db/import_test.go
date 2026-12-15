package db

import "testing"

func TestImportSettingsRollback(t *testing.T) {
	d, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.db.Exec("CREATE TRIGGER reject_label BEFORE INSERT ON adapter_labels BEGIN SELECT RAISE(FAIL, 'failed write'); END;"); err != nil {
		t.Fatal(err)
	}
	err = d.ImportSettings([]RuleRecord{{ID: "r", AppName: "test", PreferredInterface: "wifi"}}, []AdapterCapRecord{{InterfaceName: "wifi", DataQuotaMB: 20}}, []AdapterLabelRecord{{InterfaceName: "wifi", Label: "Home"}})
	if err == nil {
		t.Fatal("unexpected commit")
	}
	if got, err := d.ListRules(); err != nil || len(got) != 0 {
		t.Fatalf("rules: %+v, %v", got, err)
	}
	if got, err := d.GetAdapterCaps(); err != nil || len(got) != 0 {
		t.Fatalf("caps: %+v, %v", got, err)
	}
}
