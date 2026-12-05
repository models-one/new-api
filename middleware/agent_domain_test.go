package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupMiddlewareAgentTestDB(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	prevDB := model.DB
	model.DB = db
	InvalidateAgentDomainCache()
	require.NoError(t, db.AutoMigrate(&model.AgentDomain{}))
	t.Cleanup(func() {
		model.DB = prevDB
		InvalidateAgentDomainCache()
	})
}

func TestNormalizeHost(t *testing.T) {
	cases := map[string]string{
		"API.Example.COM:8443": "api.example.com",
		" shop.example.com. ":  "shop.example.com",
		"":                     "",
	}
	for in, want := range cases {
		assert.Equal(t, want, normalizeHost(in))
	}
}

func TestAgentDomainResolverResolvesVerifiedOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setupMiddlewareAgentTestDB(t)

	unverified := &model.AgentDomain{AgentId: 11, Domain: "pending.example.com", Verified: false}
	verified := &model.AgentDomain{AgentId: 22, Domain: "live.example.com", Verified: true}
	require.NoError(t, model.DB.Create(unverified).Error)
	require.NoError(t, model.DB.Create(verified).Error)

	r := gin.New()
	r.Use(AgentDomainResolver())
	r.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"agent_id": common.GetContextKeyInt(c, constant.ContextKeyAgentId)})
	})

	req1 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req1.Host = "pending.example.com"
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	assert.Contains(t, w1.Body.String(), `"agent_id":0`)

	req2 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req2.Host = "LIVE.Example.com:443"
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	assert.Contains(t, w2.Body.String(), `"agent_id":22`)
}
