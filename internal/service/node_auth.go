package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"panel/internal/domain"
)

// HashNodeToken returns the lowercase SHA-256 hex digest of a plaintext node token.
func HashNodeToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

func generateNodeToken() (plain, hash, prefix string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("generate node token failed: %w", err)
	}
	plain = hex.EncodeToString(buf)
	hash = HashNodeToken(plain)
	prefix = plain[:8]
	return plain, hash, prefix, nil
}

func (s *NodeService) RotateToken(ctx context.Context, id uint) (*domain.RotateTokenResponse, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	plain, hash, prefix, err := generateNodeToken()
	if err != nil {
		return nil, err
	}

	node.TokenHash = hash
	node.TokenPrefix = prefix
	node.UpdatedAt = time.Now()
	if err := s.nodeRepo.Update(ctx, node); err != nil {
		return nil, fmt.Errorf("rotate node token failed: %w", err)
	}
	s.invalidateAuthCache()

	return &domain.RotateTokenResponse{
		NodeID:      node.ID,
		TokenPrefix: prefix,
		Token:       plain,
	}, nil
}

func (s *NodeService) authNowLocked() time.Time {
	if s.authNowFn != nil {
		return s.authNowFn()
	}
	return time.Now()
}

func (s *NodeService) invalidateAuthCache() {
	s.authCacheMu.Lock()
	s.authCacheDirty = true
	s.authCacheEpoch++
	s.authCacheMu.Unlock()
	s.authFlight.Forget("auth_nodes")
}

func (s *NodeService) AuthenticateAgent(ctx context.Context, plainToken string) (*domain.Node, error) {
	token := strings.TrimSpace(plainToken)
	if token == "" {
		return nil, domain.ErrUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	hash := HashNodeToken(token)

	s.authCacheMu.RLock()
	if !s.authCacheDirty && s.authCache != nil && s.authNowLocked().Sub(s.authCacheAt) < authCacheTTL {
		node, ok := s.authCache[hash]
		s.authCacheMu.RUnlock()
		if !ok {
			return nil, domain.ErrUnauthorized
		}
		if !node.Enabled {
			return nil, domain.ErrForbidden
		}
		nodeCopy := node
		return &nodeCopy, nil
	}
	s.authCacheMu.RUnlock()

	ch := s.authFlight.DoChan("auth_nodes", func() (interface{}, error) {
		s.authCacheMu.RLock()
		if !s.authCacheDirty && s.authCache != nil && s.authNowLocked().Sub(s.authCacheAt) < authCacheTTL {
			cached := s.authCache
			s.authCacheMu.RUnlock()
			return cached, nil
		}
		startEpoch := s.authCacheEpoch
		s.authCacheMu.RUnlock()

		if s.nodeRepo == nil {
			return nil, fmt.Errorf("node repository is not configured")
		}

		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()

		nodes, err := s.nodeRepo.ListAll(loadCtx)
		if err != nil {
			return nil, err
		}

		fresh := make(map[string]domain.Node, len(nodes))
		for _, n := range nodes {
			if n.TokenHash == "" {
				continue
			}
			fresh[n.TokenHash] = n
		}

		s.authCacheMu.Lock()
		if s.authCacheEpoch == startEpoch {
			s.authCache = fresh
			s.authCacheAt = s.authNowLocked()
			s.authCacheDirty = false
		}
		s.authCacheMu.Unlock()

		return fresh, nil
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		snapshot, _ := res.Val.(map[string]domain.Node)
		node, ok := snapshot[hash]
		if !ok {
			return nil, domain.ErrUnauthorized
		}
		if !node.Enabled {
			return nil, domain.ErrForbidden
		}
		nodeCopy := node
		return &nodeCopy, nil
	}
}
