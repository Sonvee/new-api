package model

import (
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// Read the current policy from the primary database, including for historical
// records in a separate log database. A nil ID list is used for streaming exports.
func clientMappingChannels(channelIDs []int) map[int]bool {
	if DB == nil || (channelIDs != nil && len(channelIDs) == 0) {
		return nil
	}
	query := DB.Model(&Channel{}).Select("id", "setting")
	if channelIDs != nil {
		query = query.Where("id IN ?", channelIDs)
	} else {
		query = query.Where("setting LIKE ?", `%"show_model_mapping"%`)
	}
	var channels []Channel
	if err := query.Find(&channels).Error; err != nil {
		return nil
	}
	visible := make(map[int]bool)
	for _, channel := range channels {
		var setting dto.ChannelSettings
		if channel.Setting != nil && common.UnmarshalJsonStr(*channel.Setting, &setting) == nil && setting.ShowModelMapping {
			visible[channel.Id] = true
		}
	}
	return visible
}

func (log *Log) formatForUser(showMapping bool) {
	log.ChannelName = ""
	visibility := logOtherVisibilityUser
	if !showMapping {
		visibility = logOtherVisibilityUserHiddenMapping
	}
	log.formatForViewer(visibility)
}

func hideLogModelMapping(values map[string]json.RawMessage) bool {
	_, mapped := values["upstream_model_name"]
	mapped = mapped || string(values["is_model_mapped"]) == "true"
	if observation, ok := values["response_model"]; ok && !mapped {
		// Error logs can carry the response observation alone. Keep diagnostics
		// for unrelated model mismatches when the requested name went upstream.
		var names relaycommon.ResponseModel
		mapped = common.Unmarshal(observation, &names) != nil ||
			(names.UpstreamModel != "" && names.UpstreamModel != names.RequestedModel)
	}
	if !mapped {
		return false
	}
	delete(values, "is_model_mapped")
	delete(values, "upstream_model_name")
	delete(values, "response_model")
	return true
}

