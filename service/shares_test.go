package service

import (
	"strings"
	"testing"

	model2 "github.com/IceWhaleTech/CasaOS/service/model"
	"gotest.tools/assert"
)

func TestSharesConfigAccess(t *testing.T) {
	config := sharesConfig([]model2.SharesDBModel{
		{Path: "/DATA/Media", Anonymous: true},
		{Path: "/DATA/Private", Anonymous: false},
	})
	sections := strings.Split(config, "[Private]")
	assert.Equal(t, len(sections), 2)
	public, protected := sections[0], sections[1]

	assert.Assert(t, strings.Contains(public, "[Media]"))
	assert.Assert(t, strings.Contains(public, "guest ok = Yes"))
	assert.Assert(t, !strings.Contains(public, "valid users"))

	assert.Assert(t, strings.Contains(protected, "path = /DATA/Private"))
	assert.Assert(t, strings.Contains(protected, "guest ok = No"))
	assert.Assert(t, strings.Contains(protected, "valid users = "+ShareUsername))
	assert.Assert(t, !strings.Contains(protected, "guest ok = Yes"))
}
