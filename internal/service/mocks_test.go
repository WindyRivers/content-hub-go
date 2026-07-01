package service

import (
	"context"
	"sync"

	"github.com/WindyRivers/content-hub-go/internal/model"
	"github.com/WindyRivers/content-hub-go/internal/repository"
)

// The mocks below are hand-written (rather than generated) in-memory
// implementations of the repository interfaces. They are concurrency-safe so the
// same fakes can back both the plain unit tests and the concurrent-like
// integration test, where 100 goroutines race on the same post.

// ---- userRepoMock ----

type userRepoMock struct {
	mu       sync.Mutex
	byID     map[uint]*model.User
	nextID   uint
	existErr error
}

func newUserRepoMock() *userRepoMock {
	return &userRepoMock{byID: map[uint]*model.User{}, nextID: 1}
}

func (m *userRepoMock) seed(u *model.User) *model.User {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u.ID == 0 {
		u.ID = m.nextID
		m.nextID++
	}
	m.byID[u.ID] = u
	return u
}

func (m *userRepoMock) Create(_ context.Context, u *model.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u.ID = m.nextID
	m.nextID++
	m.byID[u.ID] = u
	return nil
}

func (m *userRepoMock) GetByID(_ context.Context, id uint) (*model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.byID[id]; ok {
		return u, nil
	}
	return nil, repository.ErrNotFound
}

func (m *userRepoMock) GetByUsername(_ context.Context, username string) (*model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.byID {
		if u.Username == username {
			return u, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *userRepoMock) GetByAccount(_ context.Context, account string) (*model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.byID {
		if u.Username == account || u.Email == account {
			return u, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *userRepoMock) ExistsByUsernameOrEmail(_ context.Context, username, email string) (bool, error) {
	if m.existErr != nil {
		return false, m.existErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.byID {
		if u.Username == username || u.Email == email {
			return true, nil
		}
	}
	return false, nil
}

func (m *userRepoMock) Update(_ context.Context, u *model.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.byID[u.ID] = u
	return nil
}

func (m *userRepoMock) GetByIDs(_ context.Context, ids []uint) (map[uint]*model.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[uint]*model.User{}
	for _, id := range ids {
		if u, ok := m.byID[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

// ---- followRepoMock ----

type followRepoMock struct {
	mu    sync.Mutex
	edges map[[2]uint]struct{}
}

func newFollowRepoMock() *followRepoMock {
	return &followRepoMock{edges: map[[2]uint]struct{}{}}
}

func (m *followRepoMock) Follow(_ context.Context, follower, followee uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.edges[[2]uint{follower, followee}] = struct{}{}
	return nil
}

func (m *followRepoMock) Unfollow(_ context.Context, follower, followee uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.edges, [2]uint{follower, followee})
	return nil
}

func (m *followRepoMock) IsFollowing(_ context.Context, follower, followee uint) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.edges[[2]uint{follower, followee}]
	return ok, nil
}

func (m *followRepoMock) FolloweeIDs(_ context.Context, follower uint) ([]uint, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []uint
	for e := range m.edges {
		if e[0] == follower {
			ids = append(ids, e[1])
		}
	}
	return ids, nil
}

// ---- postRepoMock ----

type postRepoMock struct {
	mu          sync.Mutex
	byID        map[uint]*model.Post
	nextID      uint
	getByIDHits int // counts GetByID calls, for the cache-penetration test
}

func newPostRepoMock() *postRepoMock {
	return &postRepoMock{byID: map[uint]*model.Post{}, nextID: 1}
}

func (m *postRepoMock) seed(p *model.Post) *model.Post {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p.ID == 0 {
		p.ID = m.nextID
		m.nextID++
	}
	if p.Status == "" {
		p.Status = model.PostActive
	}
	m.byID[p.ID] = p
	return p
}

func (m *postRepoMock) Create(_ context.Context, p *model.Post) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.ID = m.nextID
	m.nextID++
	m.byID[p.ID] = p
	return nil
}

func (m *postRepoMock) GetByID(_ context.Context, id uint) (*model.Post, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.getByIDHits++
	if p, ok := m.byID[id]; ok && p.Status == model.PostActive {
		cp := *p
		return &cp, nil
	}
	return nil, repository.ErrNotFound
}

func (m *postRepoMock) Update(_ context.Context, p *model.Post) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cur, ok := m.byID[p.ID]; ok {
		cur.Title, cur.Content, cur.Images, cur.Tags = p.Title, p.Content, p.Images, p.Tags
	}
	return nil
}

func (m *postRepoMock) SoftDelete(_ context.Context, id uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.byID[id]; ok {
		p.Status = model.PostDeleted
	}
	return nil
}

func (m *postRepoMock) ListGlobal(_ context.Context, cursor uint, limit int) ([]model.Post, error) {
	return m.list(func(p *model.Post) bool { return true }, cursor, limit), nil
}

func (m *postRepoMock) ListFollowing(_ context.Context, authorIDs []uint, cursor uint, limit int) ([]model.Post, error) {
	set := map[uint]struct{}{}
	for _, id := range authorIDs {
		set[id] = struct{}{}
	}
	return m.list(func(p *model.Post) bool { _, ok := set[p.UserID]; return ok }, cursor, limit), nil
}

func (m *postRepoMock) list(pred func(*model.Post) bool, cursor uint, limit int) []model.Post {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Collect active, matching posts newest-first (descending id).
	var all []model.Post
	for id := m.nextID; id >= 1; id-- {
		p, ok := m.byID[id]
		if !ok || p.Status != model.PostActive || !pred(p) {
			continue
		}
		if cursor > 0 && p.ID >= cursor {
			continue
		}
		all = append(all, *p)
		if len(all) >= limit {
			break
		}
	}
	return all
}

func (m *postRepoMock) SyncCounts(_ context.Context, postID uint, likeCount, commentCount int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.byID[postID]; ok {
		p.LikeCount = likeCount
		p.CommentCount = commentCount
	}
	return nil
}

// ---- likeRepoMock ----
//
// This mock emulates the (user_id, post_id) unique index that guarantees like
// idempotency: Create returns inserted=true only for the first insert of a pair,
// and the whole thing is mutex-guarded so the concurrent-like test exercises the
// real serialization behaviour.

type likeRepoMock struct {
	mu    sync.Mutex
	likes map[[2]uint]struct{}
}

func newLikeRepoMock() *likeRepoMock {
	return &likeRepoMock{likes: map[[2]uint]struct{}{}}
}

func (m *likeRepoMock) Create(_ context.Context, userID, postID uint) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := [2]uint{userID, postID}
	if _, ok := m.likes[key]; ok {
		return false, nil
	}
	m.likes[key] = struct{}{}
	return true, nil
}

func (m *likeRepoMock) Delete(_ context.Context, userID, postID uint) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := [2]uint{userID, postID}
	if _, ok := m.likes[key]; !ok {
		return false, nil
	}
	delete(m.likes, key)
	return true, nil
}

func (m *likeRepoMock) Exists(_ context.Context, userID, postID uint) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.likes[[2]uint{userID, postID}]
	return ok, nil
}

func (m *likeRepoMock) CountByPost(_ context.Context, postID uint) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for k := range m.likes {
		if k[1] == postID {
			n++
		}
	}
	return n, nil
}

// ---- commentRepoMock ----

type commentRepoMock struct {
	mu     sync.Mutex
	byID   map[uint]*model.Comment
	nextID uint
}

func newCommentRepoMock() *commentRepoMock {
	return &commentRepoMock{byID: map[uint]*model.Comment{}, nextID: 1}
}

func (m *commentRepoMock) Create(_ context.Context, c *model.Comment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c.ID = m.nextID
	m.nextID++
	m.byID[c.ID] = c
	return nil
}

func (m *commentRepoMock) GetByID(_ context.Context, id uint) (*model.Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.byID[id]; ok {
		cp := *c
		return &cp, nil
	}
	return nil, repository.ErrNotFound
}

func (m *commentRepoMock) ListByPost(_ context.Context, postID uint, cursor uint, limit int) ([]model.Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []model.Comment
	for id := m.nextID; id >= 1; id-- {
		c, ok := m.byID[id]
		if !ok || c.PostID != postID || c.ParentID != nil {
			continue
		}
		if cursor > 0 && c.ID >= cursor {
			continue
		}
		out = append(out, *c)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *commentRepoMock) ListReplies(_ context.Context, parentIDs []uint) ([]model.Comment, error) {
	set := map[uint]struct{}{}
	for _, id := range parentIDs {
		set[id] = struct{}{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []model.Comment
	for id := uint(1); id < m.nextID; id++ {
		c, ok := m.byID[id]
		if !ok || c.ParentID == nil {
			continue
		}
		if _, want := set[*c.ParentID]; want {
			out = append(out, *c)
		}
	}
	return out, nil
}

func (m *commentRepoMock) CountByPost(_ context.Context, postID uint) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for _, c := range m.byID {
		if c.PostID == postID {
			n++
		}
	}
	return n, nil
}

// Compile-time assertions that the mocks satisfy the repository interfaces.
var (
	_ repository.UserRepository    = (*userRepoMock)(nil)
	_ repository.FollowRepository  = (*followRepoMock)(nil)
	_ repository.PostRepository    = (*postRepoMock)(nil)
	_ repository.LikeRepository    = (*likeRepoMock)(nil)
	_ repository.CommentRepository = (*commentRepoMock)(nil)
)
