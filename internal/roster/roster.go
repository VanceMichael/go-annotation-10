// Package roster 维护救援队伍名册与专业能力标记。
package roster

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"quakeops/internal/model"
)

// Team 表示一支救援队伍。
//
// Skills 记录队伍已取得的专业能力等级，键为能力代码，值为等级（1 至 5）。
// 队伍在初次登记时可能尚未取得任何能力标记，随后由 Certify 逐项补录，
// 因此 Skills 必须始终是可写入的映射。
type Team struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Kind      model.TeamKind `json:"kind"`
	Base      string         `json:"base"`
	Headcount int            `json:"headcount"`
	Latitude  float64        `json:"latitude"`
	Longitude float64        `json:"longitude"`
	Standby   bool           `json:"standby"`
	Skills    map[string]int `json:"skills"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// NewTeam 构造一支救援队伍。skills 允许为 nil 或空，
// 构造出的队伍必须可以立即接受 Certify 补录能力标记。
func NewTeam(id, name string, kind model.TeamKind, base string, headcount int, skills map[string]int) *Team {
	own := make(map[string]int, len(skills))
	for code, level := range skills {
		own[code] = level
	}
	return &Team{
		ID:        id,
		Name:      name,
		Kind:      kind,
		Base:      base,
		Headcount: headcount,
		Standby:   true,
		Skills:    own,
	}
}

// Certify 为队伍补录或提升一项专业能力等级。
func (t *Team) Certify(code string, level int) error {
	code = strings.TrimSpace(code)
	if code == "" {
		return fmt.Errorf("roster: 队伍 %s 的能力代码为空", t.ID)
	}
	if level < 1 || level > 5 {
		return fmt.Errorf("roster: 队伍 %s 的能力 %s 等级 %d 越界", t.ID, code, level)
	}
	if current, ok := t.Skills[code]; ok && current >= level {
		return nil
	}
	t.Skills[code] = level
	return nil
}

// SkillLevel 返回某项能力的等级，未取得时返回 0。
func (t *Team) SkillLevel(code string) int {
	return t.Skills[code]
}

// SkillCodes 返回已取得的能力代码，按字典序排序。
func (t *Team) SkillCodes() []string {
	out := make([]string, 0, len(t.Skills))
	for code := range t.Skills {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// Roster 是线程安全的救援队伍名册。
type Roster struct {
	mu      sync.RWMutex
	teams   map[string]*Team
	regions map[string]model.Region
}

// New 构造空名册。
func New() *Roster {
	return &Roster{
		teams:   make(map[string]*Team),
		regions: make(map[string]model.Region),
	}
}

// AddRegion 登记统计分区。
func (r *Roster) AddRegion(region model.Region) error {
	if strings.TrimSpace(region.Code) == "" {
		return fmt.Errorf("roster: 分区代码为空")
	}
	if region.Population < 0 {
		return fmt.Errorf("roster: 分区 %s 人口不得为负", region.Code)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.regions[region.Code] = region
	return nil
}

// Region 返回分区信息。
func (r *Roster) Region(code string) (model.Region, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	region, ok := r.regions[code]
	if !ok {
		return model.Region{}, fmt.Errorf("%w: %s", model.ErrRegionUnknown, code)
	}
	return region, nil
}

// Regions 返回全部分区，按代码排序。
func (r *Roster) Regions() []model.Region {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.Region, 0, len(r.regions))
	for _, region := range r.regions {
		out = append(out, region)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Register 登记一支救援队伍。
func (r *Roster) Register(t *Team) error {
	if t == nil {
		return fmt.Errorf("roster: 队伍为空")
	}
	if strings.TrimSpace(t.ID) == "" {
		return fmt.Errorf("roster: 队伍编号为空")
	}
	if t.Headcount <= 0 {
		return fmt.Errorf("roster: 队伍 %s 人数必须为正", t.ID)
	}
	if _, err := model.ParseTeamKind(string(t.Kind)); err != nil {
		return fmt.Errorf("roster: 队伍 %s 类型非法: %w", t.ID, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.teams[t.ID]; exists {
		return fmt.Errorf("%w: %s", model.ErrDuplicateTeam, t.ID)
	}
	r.teams[t.ID] = t
	return nil
}

// Team 返回队伍。
func (r *Roster) Team(id string) (*Team, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.teams[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", model.ErrTeamUnknown, id)
	}
	return t, nil
}

// StandbyTeam 返回处于待命状态的队伍。
func (r *Roster) StandbyTeam(id string) (*Team, error) {
	t, err := r.Team(id)
	if err != nil {
		return nil, err
	}
	if !t.Standby {
		return nil, fmt.Errorf("%w: %s", model.ErrTeamUnavailable, id)
	}
	return t, nil
}

// Teams 返回全部队伍，按编号排序。
func (r *Roster) Teams() []*Team {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Team, 0, len(r.teams))
	for _, t := range r.teams {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// TeamsByKind 返回指定类型的队伍。
func (r *Roster) TeamsByKind(kind model.TeamKind) []*Team {
	all := r.Teams()
	out := make([]*Team, 0, len(all))
	for _, t := range all {
		if t.Kind == kind {
			out = append(out, t)
		}
	}
	return out
}

// SetStandby 设置队伍待命状态。
func (r *Roster) SetStandby(id string, standby bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.teams[id]
	if !ok {
		return fmt.Errorf("%w: %s", model.ErrTeamUnknown, id)
	}
	t.Standby = standby
	return nil
}

// Certify 为名册中的队伍补录能力标记。
func (r *Roster) Certify(id, code string, level int) error {
	t, err := r.Team(id)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return t.Certify(code, level)
}

// Counts 汇总名册规模。
type Counts struct {
	Teams     int `json:"teams"`
	Standby   int `json:"standby"`
	Regions   int `json:"regions"`
	Headcount int `json:"headcount"`
}

// Counts 返回名册规模统计。
func (r *Roster) Counts() Counts {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c := Counts{Teams: len(r.teams), Regions: len(r.regions)}
	for _, t := range r.teams {
		if t.Standby {
			c.Standby++
		}
		c.Headcount += t.Headcount
	}
	return c
}
