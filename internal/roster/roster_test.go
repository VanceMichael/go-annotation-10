package roster

import (
	"errors"
	"testing"

	"quakeops/internal/model"
)

func sampleRegion() model.Region {
	return model.Region{Code: "id-maluku", Name: "马鲁古", Population: 1_850_000, Country: "印度尼西亚"}
}

// TestNewTeamWithoutSkillsAcceptsCertify 断言登记时未预置能力的队伍可以直接补录能力标记。
func TestNewTeamWithoutSkillsAcceptsCertify(t *testing.T) {
	team := NewTeam("CN-USAR-01", "国家地震灾害紧急救援队", model.KindHeavyUSAR, "北京", 120, nil)
	if err := team.Certify("collapsed-structure-search", 4); err != nil {
		t.Fatalf("Certify 返回错误: %v", err)
	}
	if got := team.SkillLevel("collapsed-structure-search"); got != 4 {
		t.Fatalf("能力等级 = %d, 期望 4", got)
	}
}

// TestNewTeamWithEmptySkillMapAcceptsCertify 断言传入空映射时同样可以补录。
func TestNewTeamWithEmptySkillMapAcceptsCertify(t *testing.T) {
	team := NewTeam("CN-MED-02", "国家紧急医学救援队", model.KindMedical, "上海", 60, map[string]int{})
	if err := team.Certify("field-hospital", 3); err != nil {
		t.Fatalf("Certify 返回错误: %v", err)
	}
	if got := team.SkillLevel("field-hospital"); got != 3 {
		t.Fatalf("能力等级 = %d, 期望 3", got)
	}
}

// TestNewTeamDoesNotAliasCallerMap 断言构造队伍不会与调用方的映射共享存储。
func TestNewTeamDoesNotAliasCallerMap(t *testing.T) {
	src := map[string]int{"rope-rescue": 2}
	team := NewTeam("CN-ENG-03", "工程抢险队", model.KindEngineering, "成都", 45, src)
	if err := team.Certify("rope-rescue", 5); err != nil {
		t.Fatalf("Certify 返回错误: %v", err)
	}
	if src["rope-rescue"] != 2 {
		t.Fatalf("调用方映射被改动: %v", src)
	}
	if team.SkillLevel("rope-rescue") != 5 {
		t.Fatalf("队伍能力未更新: %v", team.Skills)
	}
}

// TestCertifyMultipleSkillsOnFreshTeam 断言新登记队伍可连续补录多项能力。
func TestCertifyMultipleSkillsOnFreshTeam(t *testing.T) {
	team := NewTeam("CN-COM-04", "应急通信保障队", model.KindCommunication, "广州", 30, nil)
	items := map[string]int{"satellite-link": 5, "uav-relay": 3, "mesh-network": 2}
	for code, level := range items {
		if err := team.Certify(code, level); err != nil {
			t.Fatalf("Certify(%s) 返回错误: %v", code, err)
		}
	}
	codes := team.SkillCodes()
	if len(codes) != 3 {
		t.Fatalf("能力项数 = %d, 期望 3; 实际 %v", len(codes), codes)
	}
	for code, level := range items {
		if got := team.SkillLevel(code); got != level {
			t.Errorf("能力 %s 等级 = %d, 期望 %d", code, got, level)
		}
	}
}

func TestCertifyKeepsHigherLevel(t *testing.T) {
	team := NewTeam("CN-USAR-05", "省级救援队", model.KindMediumUSAR, "昆明", 55, map[string]int{"shoring": 4})
	if err := team.Certify("shoring", 2); err != nil {
		t.Fatalf("Certify 返回错误: %v", err)
	}
	if got := team.SkillLevel("shoring"); got != 4 {
		t.Fatalf("已有更高等级不应被降级, 实际 %d", got)
	}
}

func TestCertifyRejectsBadInput(t *testing.T) {
	team := NewTeam("CN-USAR-06", "队伍", model.KindHeavyUSAR, "西安", 80, nil)
	if err := team.Certify("  ", 3); err == nil {
		t.Errorf("空能力代码应返回错误")
	}
	for _, level := range []int{0, -1, 6} {
		if err := team.Certify("x", level); err == nil {
			t.Errorf("等级 %d 应返回错误", level)
		}
	}
}

// TestRosterCertifyOnRegisteredTeamWithoutSkills 断言名册层补录能力对未预置能力的队伍同样有效。
func TestRosterCertifyOnRegisteredTeamWithoutSkills(t *testing.T) {
	r := New()
	if err := r.AddRegion(sampleRegion()); err != nil {
		t.Fatalf("AddRegion 失败: %v", err)
	}
	team := NewTeam("CN-USAR-07", "重型救援队", model.KindHeavyUSAR, "武汉", 110, nil)
	if err := r.Register(team); err != nil {
		t.Fatalf("Register 失败: %v", err)
	}
	if err := r.Certify("CN-USAR-07", "heavy-lifting", 5); err != nil {
		t.Fatalf("Roster.Certify 返回错误: %v", err)
	}
	got, err := r.Team("CN-USAR-07")
	if err != nil {
		t.Fatalf("Team 失败: %v", err)
	}
	if got.SkillLevel("heavy-lifting") != 5 {
		t.Fatalf("能力未写入: %v", got.Skills)
	}
}

func TestRegisterDuplicate(t *testing.T) {
	r := New()
	team := NewTeam("CN-USAR-08", "队伍", model.KindHeavyUSAR, "北京", 100, nil)
	if err := r.Register(team); err != nil {
		t.Fatalf("Register 失败: %v", err)
	}
	if err := r.Register(team); !errors.Is(err, model.ErrDuplicateTeam) {
		t.Fatalf("重复登记应返回 ErrDuplicateTeam, 实际 %v", err)
	}
}

func TestRegisterValidation(t *testing.T) {
	r := New()
	if err := r.Register(nil); err == nil {
		t.Errorf("nil 队伍应返回错误")
	}
	if err := r.Register(NewTeam("", "x", model.KindMedical, "北京", 10, nil)); err == nil {
		t.Errorf("空编号应返回错误")
	}
	if err := r.Register(NewTeam("T1", "x", model.KindMedical, "北京", 0, nil)); err == nil {
		t.Errorf("人数为 0 应返回错误")
	}
	if err := r.Register(NewTeam("T2", "x", model.TeamKind("ufo"), "北京", 10, nil)); err == nil {
		t.Errorf("非法类型应返回错误")
	}
}

func TestStandbyTeam(t *testing.T) {
	r := New()
	if err := r.Register(NewTeam("CN-MED-09", "医疗队", model.KindMedical, "杭州", 40, nil)); err != nil {
		t.Fatalf("Register 失败: %v", err)
	}
	if _, err := r.StandbyTeam("CN-MED-09"); err != nil {
		t.Fatalf("待命队伍应可取出: %v", err)
	}
	if err := r.SetStandby("CN-MED-09", false); err != nil {
		t.Fatalf("SetStandby 失败: %v", err)
	}
	if _, err := r.StandbyTeam("CN-MED-09"); !errors.Is(err, model.ErrTeamUnavailable) {
		t.Fatalf("非待命队伍应返回 ErrTeamUnavailable, 实际 %v", err)
	}
	if _, err := r.StandbyTeam("NOPE"); !errors.Is(err, model.ErrTeamUnknown) {
		t.Fatalf("未知队伍应返回 ErrTeamUnknown, 实际 %v", err)
	}
}

func TestRegionLookup(t *testing.T) {
	r := New()
	if err := r.AddRegion(sampleRegion()); err != nil {
		t.Fatalf("AddRegion 失败: %v", err)
	}
	if _, err := r.Region("id-maluku"); err != nil {
		t.Fatalf("Region 失败: %v", err)
	}
	if _, err := r.Region("nope"); !errors.Is(err, model.ErrRegionUnknown) {
		t.Fatalf("未知分区应返回 ErrRegionUnknown, 实际 %v", err)
	}
	if got := len(r.Regions()); got != 1 {
		t.Fatalf("分区数 = %d, 期望 1", got)
	}
}

func TestCountsAndKindFilter(t *testing.T) {
	r := New()
	teams := []*Team{
		NewTeam("A1", "重型", model.KindHeavyUSAR, "北京", 120, nil),
		NewTeam("A2", "中型", model.KindMediumUSAR, "西安", 60, nil),
		NewTeam("A3", "医疗", model.KindMedical, "上海", 40, nil),
	}
	for _, t2 := range teams {
		if err := r.Register(t2); err != nil {
			t.Fatalf("Register 失败: %v", err)
		}
	}
	if err := r.SetStandby("A2", false); err != nil {
		t.Fatalf("SetStandby 失败: %v", err)
	}
	c := r.Counts()
	if c.Teams != 3 || c.Standby != 2 || c.Headcount != 220 {
		t.Fatalf("Counts = %+v", c)
	}
	if got := r.TeamsByKind(model.KindMedical); len(got) != 1 || got[0].ID != "A3" {
		t.Fatalf("TeamsByKind = %+v", got)
	}
}
