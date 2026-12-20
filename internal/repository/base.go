package repository

import (
	"context"
	"reflect"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ── 查询选项 ──

// QueryOptions 用于构建动态查询条件，是各查询方法（GetOne/List/PageList 等）的入参。
//
// 安全提醒：Where/Search/Order/Select/Group 中的“字段名”会被直接拼进 SQL（GORM
// 不会对标识符做参数化处理）。它们只能来自可信的服务端代码，绝不能直接采用
// 客户端输入，否则会引入 SQL 注入风险。
type QueryOptions struct {
	Where  map[string]interface{} // 等值条件（字段名 -> 值），多个条件之间按 AND 拼接
	Search map[string]string      // 字段名 -> 关键字：渲染成 "field LIKE %kw%" 的模糊查询
	Conds  []Cond                 // 原始 SQL 条件，用于区间、跨字段 OR 等 Where/Search 表达不了的谓词
	Order  []string               // 排序规则，例如 ["created_at DESC", "id ASC"]
	// OrderClauses 用于需要按数据库方言正确引用列名的排序（例如 PostgreSQL 的保留字列）。
	OrderClauses []clause.Expression
	Preloads     []string // 需要预加载的关联（如 "Roles"），可避免 N+1 查询
	Select       []string // 要查询的列（投影），用于只取部分字段
	Group        string
	Having       map[string]interface{}
}

// Cond 表示一段原始 SQL 查询片段，用来表达 Where（等值）和 Search（单字段
// LIKE）覆盖不了的条件——比如区间、跨多字段的 OR、IN 等。Query 会被原样传给
// GORM 的 Where；与 QueryOptions 的其他字段一样，它应当是可信的服务端 SQL，
// 绝不能来自客户端输入。
type Cond struct {
	Query string
	Args  []interface{}
}

// applyFilter 只应用“筛选行”相关的条件（Where/Search/Conds/Group/Having）。
// List 与 Count 都经过它，保证“统计总数”与“实际取数”使用的是同一套过滤条件。
func (q *QueryOptions) applyFilter(db *gorm.DB) *gorm.DB {
	if q == nil {
		return db
	}
	if len(q.Where) > 0 {
		db = db.Where(q.Where)
	}
	for field, kw := range q.Search {
		if kw != "" {
			db = db.Where(field+" LIKE ?", "%"+kw+"%")
		}
	}
	for _, c := range q.Conds {
		if c.Query != "" {
			db = db.Where(c.Query, c.Args...)
		}
	}
	if q.Group != "" {
		db = db.Group(q.Group)
	}
	if len(q.Having) > 0 {
		db = db.Having(q.Having)
	}
	return db
}

// applyAll 在筛选条件之上，再叠加列选择（Select）、排序（Order）与预加载
// （Preloads），由 List/GetOne/PageList 等需要返回完整结果的查询使用。
func (q *QueryOptions) applyAll(db *gorm.DB) *gorm.DB {
	db = q.applyFilter(db)
	if q == nil {
		return db
	}
	if len(q.Select) > 0 {
		db = db.Select(q.Select)
	}
	for _, o := range q.Order {
		db = db.Order(o)
	}
	for _, o := range q.OrderClauses {
		db = db.Order(o)
	}
	for _, p := range q.Preloads {
		db = db.Preload(p)
	}
	return db
}

// ── 泛型基础仓储 ──

// BaseRepo 是泛型基础仓储：类型参数 T 代表它要操作的模型（如 model.SysUser）。
// 具体仓储通过内嵌 BaseRepo[model.SysXxx] 即可直接获得一整套通用 CRUD 方法，
// 不必为每个模型重复编写样板代码；这些方法都接收 ctx，并遵循 ctx 中携带的
// 事务（见 Transaction）。
//
// 多租户：tenantScoped=true 的仓储（用户/角色/菜单/配置/操作日志）在
// ctx 携带租户时（见 WithTenant），查询会自动追加 tenant_id 过滤、
// 新建记录会自动回填租户，从而保证“请求只能读写本租户数据”。
// sys_api 与 sys_tenant 为平台级表，tenantScoped=false，不参与过滤。
type BaseRepo[T any] struct {
	tenantScoped bool
}

// scopedDB 返回绑定了 ctx 的 *gorm.DB：若仓储需要租户隔离且 ctx 携带租户，
// 则自动追加 tenant_id = ? 条件。租户表/sys_api 等平台级仓储或未携带租户
// 的调用（种子、后台任务）不追加条件，保持原有行为。
func (r BaseRepo[T]) scopedDB(ctx context.Context) *gorm.DB {
	db := dbFrom(ctx)
	if r.tenantScoped {
		if tid, ok := TenantFrom(ctx); ok {
			db = db.Where("tenant_id = ?", tid)
		}
	}
	return db
}

// setTenantIDOnCreate 通过反射给“内嵌/定义了 TenantID 字段”的模型回填租户，
// 避免调用方漏传租户导致数据误落平台租户（0）。仅对 ctx 携带租户且
// 字段仍为 0 时生效。
func (r BaseRepo[T]) setTenantIDOnCreate(m *T, ctx context.Context) {
	if !r.tenantScoped {
		return
	}
	tid, ok := TenantFrom(ctx)
	if !ok {
		return
	}
	v := reflect.ValueOf(m)
	if v.Kind() == reflect.Ptr {
		v = v.Elem()
	}
	f := v.FieldByName("TenantID")
	if f.IsValid() && f.CanSet() && f.Uint() == 0 {
		f.SetUint(uint64(tid))
	}
}

func (r BaseRepo[T]) Create(ctx context.Context, m *T) error {
	r.setTenantIDOnCreate(m, ctx)
	return dbFrom(ctx).Create(m).Error
}

// GetByID 按主键加载记录；变长参数 preloads 用于指定需要一并预加载的关联
// （如 GetByID(ctx, id, "Roles")）。错误会原样返回、不做包装——其中包括
// gorm.ErrRecordNotFound，调用方可以放心用 errors.Is 判断“记录不存在”。
// 租户隔离仓储会自动带上 tenant_id 条件，跨租户猜 ID 只会得到“记录不存在”。
func (r BaseRepo[T]) GetByID(ctx context.Context, id uint, preloads ...string) (*T, error) {
	q := r.scopedDB(ctx)
	for _, p := range preloads {
		q = q.Preload(p)
	}
	var m T
	if err := q.First(&m, id).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

// GetOne 返回第一条符合查询选项 q 的记录（支持 Where/Search/Order/Preload/
// Select）。与 GetByID 一样，没有任何匹配时返回 gorm.ErrRecordNotFound，
// 调用方可用 errors.Is 判断——很适合“按某个唯一列取单条记录”的场景。
func (r BaseRepo[T]) GetOne(ctx context.Context, q *QueryOptions) (*T, error) {
	var m T
	if err := q.applyAll(r.scopedDB(ctx).Model(new(T))).First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

// Update 只更新指定的字段（如 "Name"、"Status"）。显式列出字段可以避免 Save
// 对关联字段的隐式回写；一个字段都不传时则退化为 Save，即整行更新。
func (r BaseRepo[T]) Update(ctx context.Context, m *T, fields ...string) error {
	if len(fields) == 0 {
		return r.scopedDB(ctx).Save(m).Error
	}
	return r.scopedDB(ctx).Model(m).Select(fields).Updates(m).Error
}

// Delete 按主键删除记录。本项目模型都内嵌了 gorm.DeletedAt（见 model.BaseModel），
// 因此这里执行的是软删除：GORM 会把删除翻译成“UPDATE deleted_at = 当前时间”，
// 数据行仍留在表中，且后续普通查询会自动过滤掉这些已删除的行。
func (r BaseRepo[T]) Delete(ctx context.Context, id uint) error {
	var m T
	return r.scopedDB(ctx).Delete(&m, id).Error
}

// HardDelete 物理删除记录（真正执行 DELETE，行不再保留）。Unscoped() 的作用是
// 让 GORM 跳过软删除逻辑，适用于必须彻底清理数据的场景。
func (r BaseRepo[T]) HardDelete(ctx context.Context, id uint) error {
	var m T
	return r.scopedDB(ctx).Unscoped().Delete(&m, id).Error
}

func (r BaseRepo[T]) Count(ctx context.Context, q *QueryOptions) (int64, error) {
	var total int64
	if err := q.applyFilter(r.scopedDB(ctx).Model(new(T))).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// Exists 判断是否存在满足 q 的记录——本质是 Count>0 的薄封装，适合做唯一性
// 校验，无需把整行数据加载出来。
func (r BaseRepo[T]) Exists(ctx context.Context, q *QueryOptions) (bool, error) {
	total, err := r.Count(ctx, q)
	if err != nil {
		return false, err
	}
	return total > 0, nil
}

func (r BaseRepo[T]) List(ctx context.Context, q *QueryOptions) ([]T, error) {
	var list []T
	if err := q.applyAll(r.scopedDB(ctx).Model(new(T))).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// PageList 分页查询，返回（当前页数据, 总条数, error）。
// 先 Count 出满足条件的总条数，再用 Offset((page-1)*pageSize) 跳过前面各页
// 的数据，配合 Limit(pageSize) 只取本页记录（page 从 1 开始计）。
func (r BaseRepo[T]) PageList(ctx context.Context, page, pageSize int, q *QueryOptions) ([]T, int64, error) {
	total, err := r.Count(ctx, q)
	if err != nil {
		return nil, 0, err
	}
	var list []T
	db := q.applyAll(r.scopedDB(ctx).Model(new(T)))
	if err := db.Offset((page - 1) * pageSize).Limit(pageSize).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}
