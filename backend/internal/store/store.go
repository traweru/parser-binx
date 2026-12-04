package store

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/traweru/parser-binx/internal/models"
)

// Store is the primary persistence facade. Redis is optional; memory always works.
type Store struct {
	mem    *MemoryStore
	rdb    *redis.Client
	ttlMin int
}

func New(redisURL string, historyMinutes int) *Store {
	s := &Store{
		mem:    NewMemoryStore(historyMinutes),
		ttlMin: historyMinutes,
	}
	if redisURL == "" {
		log.Println("store: using in-memory only (REDIS_URL empty)")
		return s
	}
	opt, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Printf("store: invalid REDIS_URL, falling back to memory: %v", err)
		return s
	}
	rdb := redis.NewClient(opt)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Printf("store: redis unreachable, falling back to memory: %v", err)
		_ = rdb.Close()
		return s
	}
	s.rdb = rdb
	log.Println("store: redis connected")
	return s
}

func (s *Store) SetLive(spreads []models.Spread) {
	s.mem.SetLive(spreads)
	if s.rdb == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	b, err := json.Marshal(spreads)
	if err != nil {
		return
	}
	_ = s.rdb.Set(ctx, "spread:live", b, 0).Err()
	now := time.Now().UTC()
	pipe := s.rdb.Pipeline()
	for _, sp := range spreads {
		item, err := json.Marshal(sp)
		if err != nil {
			continue
		}
		score := float64(sp.SeenAt.UnixMilli())
		if sp.SeenAt.IsZero() {
			score = float64(now.UnixMilli())
		}
		pipe.ZAdd(ctx, "spread:history", redis.Z{Score: score, Member: string(item)})
	}
	cut := float64(now.Add(-time.Duration(s.ttlMin) * time.Minute).UnixMilli())
	pipe.ZRemRangeByScore(ctx, "spread:history", "-inf", strconv.FormatFloat(cut, 'f', 0, 64))
	_, _ = pipe.Exec(ctx)
}

func (s *Store) Live() []models.Spread {
	return s.mem.Live()
}

func (s *Store) History(minutes int) []models.Spread {
	return s.mem.History(minutes)
}

func (s *Store) AddCall(c models.Call) { s.mem.AddCall(c) }
func (s *Store) Calls() []models.Call  { return s.mem.Calls() }
func (s *Store) HasCall(symbol string) (bool, string) {
	return s.mem.HasCall(symbol)
}
func (s *Store) AddChannel(name string)    { s.mem.AddChannel(name) }
func (s *Store) RemoveChannel(name string) { s.mem.RemoveChannel(name) }
func (s *Store) Channels() []string        { return s.mem.Channels() }
func (s *Store) IsWatchedChannel(name string) bool {
	return s.mem.IsWatchedChannel(name)
}

func (s *Store) Close() error {
	if s.rdb != nil {
		return s.rdb.Close()
	}
	return nil
}
