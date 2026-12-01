package service

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"tg-downloader/env"
	"tg-downloader/env/accesslevel"
	"tg-downloader/src/core"
	"tg-downloader/src/core/logger"
	"tg-downloader/src/features/bot/data/converter"
	"tg-downloader/src/features/bot/domain/entity"
	"tg-downloader/src/features/bot/domain/repository"
	iPotTokenRepo "tg-downloader/src/features/pottoken/domain/repository"
	systemEntity "tg-downloader/src/features/system/domain/entity"
	systemRepo "tg-downloader/src/features/system/domain/repository"
)

type BotService struct {
	botRepo         repository.IBotRepository
	cacheRepo       repository.IBotCacheRepository
	mediaCacheRepo  repository.IMediaCacheRepository
	systemRepo      systemRepo.ISystemRepository
	potTokenChecker iPotTokenRepo.IPOTokenRepository
	environment     env.TGDownloader
	converter       *converter.EnvCommandToCommandConverter
	logger          *logger.Logger
}

// NewBotService creates a new BotService with all required dependencies.
// The logger parameter allows dynamic control of logging behavior.
func NewBotService(botRepo repository.IBotRepository, cacheRepo repository.IBotCacheRepository, mediaCacheRepo repository.IMediaCacheRepository, systemRepo systemRepo.ISystemRepository, potTokenChecker iPotTokenRepo.IPOTokenRepository, environment env.TGDownloader, logger *logger.Logger) *BotService {
	return &BotService{
		botRepo:         botRepo,
		cacheRepo:       cacheRepo,
		mediaCacheRepo:  mediaCacheRepo,
		systemRepo:      systemRepo,
		potTokenChecker: potTokenChecker,
		environment:     environment,
		converter:       converter.NewEnvCommandToCommandConverter(),
		logger:          logger,
	}
}

func (s *BotService) UpdateCommandsForUser(userID int64, userName string) error {
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return err
	}

	commands := s.filterCommands(isAdmin, true)
	return s.botRepo.SetCommandsForDirectMessages(userID, commands)
}

func (s *BotService) UpdateCommandsForGroupUser(chatID int64, userID int64, userName string) error {
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return err
	}

	commands := s.filterCommands(isAdmin, false)
	return s.botRepo.SetCommandsForChatMember(chatID, userID, commands)
}

func (s *BotService) filterCommands(isAdmin bool, isDirectMessage bool) []entity.Command {
	var filteredCommands []entity.Command
	codec := s.converter.Convert()

	for _, envCommand := range s.environment.CommandConfiguration.Commands {
		if !isAdmin && envCommand.AccessLevel == accesslevel.Admin {
			continue
		}

		if s.isCommandApplicableForContext(envCommand, isDirectMessage) {
			command := codec.Convert(envCommand)
			filteredCommands = append(filteredCommands, command)
		}
	}

	return filteredCommands
}

func (s *BotService) isCommandApplicableForContext(command env.Command, isDirectMessage bool) bool {
	if isDirectMessage {
		return s.isDirectMessageCommand(command)
	}
	return s.isGroupCommand(command)
}

func (s *BotService) isDirectMessageCommand(command env.Command) bool {
	directCommands := map[string]bool{
		core.GetBotCommandsKey: true,
		core.GetServerLoadKey:  true,
		core.GetAllGroupsKey:   true,
		core.DeleteGroupKey:    true,
	}

	for key, envCmd := range s.environment.CommandConfiguration.Commands {
		if envCmd.Command == command.Command && envCmd.Description == command.Description {
			return directCommands[key]
		}
	}
	return false
}

func (s *BotService) isGroupCommand(command env.Command) bool {
	groupCommands := map[string]bool{
		core.ActivateCommandKey:   true,
		core.DeactivateCommandKey: true,
		core.GetBotCommandsKey:    true,
		core.LoadResourceKey:      true,
	}

	for key, envCmd := range s.environment.CommandConfiguration.Commands {
		if envCmd.Command == command.Command && envCmd.Description == command.Description {
			return groupCommands[key]
		}
	}
	return false
}

func (s *BotService) GetBotEvents() entity.BotEvents {
	return s.botRepo.ReceiveEvents()
}

func (s *BotService) ActivateGroup(groupID int64, userID int64, userName string) error {
	// Check if user is admin
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return s.sendGroupMessage(groupID, "❌ Error checking admin status")
	}

	if !isAdmin {
		return s.sendGroupMessage(groupID, "❌ Only admins can activate groups")
	}

	// Convert groupID to string for cache operations
	groupIDStr := strconv.FormatInt(groupID, 10)

	// Check if group doesn't exist (GetGroup should return error if not found)
	_, err = s.cacheRepo.GetGroup(groupIDStr)
	if err == nil {
		// Group already exists
		return s.sendGroupMessage(groupID, "⚠️ Group already activated")
	}

	// Create and save new group
	group := &entity.Group{
		GroupID:       groupIDStr,
		AdminUserName: userName,
	}

	err = s.cacheRepo.WriteGroup(group)
	if err != nil {
		return s.sendGroupMessage(groupID, "❌ Error activating group")
	}

	return s.sendGroupMessage(groupID, "✅ Group activated for downloading")
}

func (s *BotService) sendGroupMessage(groupID int64, message string) error {
	return s.botRepo.SendGroupMessage(groupID, message)
}

func (s *BotService) DeactivateGroup(groupID int64, userID int64, userName string) error {
	// Check if user is admin
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return s.sendGroupMessage(groupID, "❌ Error checking admin status")
	}

	if !isAdmin {
		return s.sendGroupMessage(groupID, "❌ Only admins can deactivate groups")
	}

	// Convert groupID to string for cache operations
	groupIDStr := strconv.FormatInt(groupID, 10)

	// Check if group exists
	_, err = s.cacheRepo.GetGroup(groupIDStr)
	if err != nil {
		// Group doesn't exist
		return s.sendGroupMessage(groupID, "⚠️ Group is not activated")
	}

	// Delete group from cache
	err = s.cacheRepo.DeleteGroup(groupIDStr)
	if err != nil {
		return s.sendGroupMessage(groupID, "❌ Error deactivating group")
	}

	return s.sendGroupMessage(groupID, "✅ Group deactivated")
}

func (s *BotService) DeleteGroup(groupID int64, userID int64, userName string) error {
	// Check if user is admin
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return s.sendDirectMessage(userID, "❌ Error checking admin status")
	}

	if !isAdmin {
		return s.sendDirectMessage(userID, "❌ Only admins can delete groups")
	}

	// Convert groupID to string for cache operations
	groupIDStr := strconv.FormatInt(groupID, 10)

	// Check if group exists
	_, err = s.cacheRepo.GetGroup(groupIDStr)
	if err != nil {
		// Group doesn't exist
		return s.sendDirectMessage(userID, fmt.Sprintf("⚠️ Group %d is not found", groupID))
	}

	// Delete group from cache
	err = s.cacheRepo.DeleteGroup(groupIDStr)
	if err != nil {
		return s.sendDirectMessage(userID, fmt.Sprintf("❌ Error deleting group %d", groupID))
	}

	return s.sendDirectMessage(userID, fmt.Sprintf("✅ Group %d deleted successfully", groupID))
}

func (s *BotService) GetAllGroups(userID int64, userName string) error {
	// Check if user is admin
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return s.sendDirectMessage(userID, "❌ Error checking admin status")
	}

	if !isAdmin {
		return s.sendDirectMessage(userID, "❌ Only admins can view all groups")
	}

	// Get all groups for this admin
	groups, err := s.cacheRepo.GetAllGroupsByUserName(userName)
	if err != nil {
		return s.sendDirectMessage(userID, "❌ Error retrieving groups")
	}

	if len(groups) == 0 {
		return s.sendDirectMessage(userID, "📝 No groups found")
	}

	// Fetch chat info in parallel and format message
	results := s.fetchGroupInfoInParallel(groups)
	message := s.formatGroupsMessage(results)

	return s.sendDirectMessage(userID, message)
}

type groupResult struct {
	index    int
	group    *entity.Group
	chatInfo *entity.ChatInfo
	err      error
}

func (s *BotService) fetchGroupInfoInParallel(groups []*entity.Group) []groupResult {
	resultChan := make(chan groupResult, len(groups))

	// Launch goroutines for parallel chat info requests
	for i, group := range groups {
		go s.fetchSingleGroupInfo(i, group, resultChan)
	}

	// Collect results
	results := make([]groupResult, len(groups))
	for i := 0; i < len(groups); i++ {
		result := <-resultChan
		results[result.index] = result
	}

	return results
}

func (s *BotService) fetchSingleGroupInfo(index int, group *entity.Group, resultChan chan<- groupResult) {
	groupID, parseErr := strconv.ParseInt(group.GroupID, 10, 64)
	if parseErr != nil {
		resultChan <- groupResult{index, group, nil, parseErr}
		return
	}

	chatInfo, chatErr := s.botRepo.GetChatInfo(groupID)
	resultChan <- groupResult{index, group, chatInfo, chatErr}
}

func (s *BotService) formatGroupsMessage(results []groupResult) string {
	message := fmt.Sprintf("📋 ACTIVE GROUPS (%d):\n\n", len(results))

	for _, result := range results {
		if result.err != nil || result.chatInfo == nil {
			message += s.formatGroupEntryWithError(result)
		} else {
			message += s.formatGroupEntryWithInfo(result)
		}
	}

	return message
}

func (s *BotService) formatGroupEntryWithError(result groupResult) string {
	return fmt.Sprintf("%d. Group ID: %s (Admin: %s) - ⚠️ Info unavailable\n",
		result.index+1, result.group.GroupID, result.group.AdminUserName)
}

func (s *BotService) formatGroupEntryWithInfo(result groupResult) string {
	return fmt.Sprintf("%d. %s\n   ID: %s\n   Type: %s\n   Admin: %s\n\n",
		result.index+1, strings.ToUpper(result.chatInfo.Title), result.group.GroupID,
		result.chatInfo.Type, result.group.AdminUserName)
}

func (s *BotService) HandleDirectError(userID int64, userName string, message string) error {
	return s.sendDirectMessage(userID, message)
}

func (s *BotService) HandleGroupError(groupID int64, message string) error {
	return s.sendGroupMessage(groupID, message)
}

func (s *BotService) GetServerLoad(userID int64, userName string) error {
	// Check if user is admin
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return s.sendDirectMessage(userID, "❌ Error checking admin status")
	}

	if !isAdmin {
		return s.sendDirectMessage(userID, "❌ Only admins can view server load")
	}

	// Get system information
	systemInfo, err := s.systemRepo.GetSystemInfo()
	if err != nil {
		return s.sendDirectMessage(userID, "❌ Error retrieving system information")
	}

	// Format and send system information
	message := s.formatSystemInfo(systemInfo)
	return s.sendDirectMessage(userID, message)
}

func (s *BotService) formatSystemInfo(info *systemEntity.SystemInfo) string {
	var builder strings.Builder

	builder.WriteString("🖥️ SERVER LOAD INFORMATION\n\n")

	// Host Information
	if info.Host != nil {
		builder.WriteString("🖥️ HOST INFORMATION:\n")

		hostInfo := info.Host

		if hostInfo.Hostname != nil {
			builder.WriteString(fmt.Sprintf("Hostname: %s\n", *hostInfo.Hostname))
		}
		if hostInfo.OS != nil && hostInfo.PlatformVersion != nil {
			builder.WriteString(fmt.Sprintf("OS: %s %s\n", *hostInfo.OS, *hostInfo.PlatformVersion))
		} else if hostInfo.OS != nil {
			builder.WriteString(fmt.Sprintf("OS: %s\n", *hostInfo.OS))
		}
		if hostInfo.Platform != nil && hostInfo.KernelArch != nil {
			builder.WriteString(fmt.Sprintf("Platform: %s (%s)\n", *hostInfo.Platform, *hostInfo.KernelArch))
		} else if hostInfo.Platform != nil {
			builder.WriteString(fmt.Sprintf("Platform: %s\n", *hostInfo.Platform))
		}
		if hostInfo.UptimeFormatted != nil {
			builder.WriteString(fmt.Sprintf("Uptime: %s\n", *hostInfo.UptimeFormatted))
		}
		builder.WriteString("\n")
	}

	// CPU Information
	if info.CPU != nil {
		builder.WriteString("⚡ CPU INFORMATION:\n")

		cpuInfo := info.CPU

		if cpuInfo.ModelName != nil {
			builder.WriteString(fmt.Sprintf("Model: %s\n", *cpuInfo.ModelName))
		}
		if cpuInfo.PhysicalCores != nil && cpuInfo.LogicalCores != nil {
			builder.WriteString(fmt.Sprintf("Cores: %d physical, %d logical\n", *cpuInfo.PhysicalCores, *cpuInfo.LogicalCores))
		} else if cpuInfo.PhysicalCores != nil {
			builder.WriteString(fmt.Sprintf("Physical Cores: %d\n", *cpuInfo.PhysicalCores))
		} else if cpuInfo.LogicalCores != nil {
			builder.WriteString(fmt.Sprintf("Logical Cores: %d\n", *cpuInfo.LogicalCores))
		}
		if cpuInfo.UsagePercent != nil {
			builder.WriteString(fmt.Sprintf("Usage: %.1f%%\n", *cpuInfo.UsagePercent))
		}
		if cpuInfo.Speed != nil && *cpuInfo.Speed > 0 {
			builder.WriteString(fmt.Sprintf("Speed: %.0f MHz\n", *cpuInfo.Speed))
		}
		builder.WriteString("\n")
	}

	// Memory Information
	if info.Memory != nil {
		builder.WriteString("💾 MEMORY INFORMATION:\n")

		memory := info.Memory

		if memory.TotalFormatted != nil {
			builder.WriteString(fmt.Sprintf("Total: %s\n", *memory.TotalFormatted))
		}
		if memory.UsedFormatted != nil && memory.UsedPercent != nil {
			builder.WriteString(fmt.Sprintf("Used: %s (%.1f%%)\n", *memory.UsedFormatted, *memory.UsedPercent))
		} else if memory.UsedFormatted != nil {
			builder.WriteString(fmt.Sprintf("Used: %s\n", *memory.UsedFormatted))
		}
		if memory.AvailableFormatted != nil {
			builder.WriteString(fmt.Sprintf("Available: %s\n", *memory.AvailableFormatted))
		}
		if memory.SwapTotal != nil && *memory.SwapTotal > 0 {
			if memory.SwapUsedFormatted != nil && memory.SwapTotalFormatted != nil && memory.SwapPercent != nil {
				builder.WriteString(fmt.Sprintf("Swap: %s / %s (%.1f%%)\n",
					*memory.SwapUsedFormatted, *memory.SwapTotalFormatted, *memory.SwapPercent))
			}
		}
		builder.WriteString("\n")
	}

	// Show any collection errors
	if len(info.Errors) > 0 {
		builder.WriteString("⚠️ COLLECTION WARNINGS:\n")
		for _, err := range info.Errors {
			builder.WriteString(fmt.Sprintf("%s\n", err))
		}
		builder.WriteString("\n")
	}

	// PO Token Server Status
	builder.WriteString("🔑 PO TOKEN SERVER:\n")
	potURL := s.potTokenChecker.ProviderURL()
	if potURL == "" {
		builder.WriteString("Status: disabled (no URL configured)\n")
	} else if s.potTokenChecker.IsReachable() {
		builder.WriteString(fmt.Sprintf("Status: online (%s)\n", potURL))
	} else {
		builder.WriteString(fmt.Sprintf("Status: unreachable (%s)\n", potURL))
	}
	builder.WriteString("\n")

	builder.WriteString(fmt.Sprintf("🕐 Collected at: %s", info.Timestamp.Format("2006-01-02 15:04:05")))

	return builder.String()
}

func (s *BotService) GetDirectCommands(userID int64, userName string) error {
	// Check if user is admin to determine available commands
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return s.sendDirectMessage(userID, "❌ Error checking admin status")
	}

	// Get filtered commands for direct messages
	commands := s.filterCommands(isAdmin, true)

	// Format and send command list
	message := s.formatCommandList(commands, "Direct Message", isAdmin)
	return s.sendDirectMessage(userID, message)
}

func (s *BotService) GetGroupCommands(groupID int64, userID int64, userName string) error {
	// Check if user is admin to determine available commands
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		return s.sendGroupMessage(groupID, "❌ Error checking admin status")
	}

	// Get filtered commands for group messages
	commands := s.filterCommands(isAdmin, false)

	// Format and send command list
	message := s.formatCommandList(commands, "Group", isAdmin)
	return s.sendGroupMessage(groupID, message)
}

func (s *BotService) formatCommandList(commands []entity.Command, context string, isAdmin bool) string {
	var builder strings.Builder

	builder.WriteString(fmt.Sprintf("🤖 AVAILABLE %s COMMANDS:\n\n", strings.ToUpper(context)))

	if len(commands) == 0 {
		builder.WriteString("No commands available for your access level.\n")
		return builder.String()
	}

	// Sort commands by command string for consistent display
	for _, cmd := range commands {
		builder.WriteString(fmt.Sprintf("%s - %s\n", cmd.Command, cmd.Description))
	}

	builder.WriteString("\n")

	if isAdmin {
		builder.WriteString("👑 You have administrator privileges\n")
	} else {
		builder.WriteString("👤 You have user privileges\n")
	}

	builder.WriteString("ℹ️ Use any command to see it in action!")

	return builder.String()
}

func (s *BotService) LoadResource(groupID int64, link string) (int, bool, error) {
	// Check if group is activated first
	groupIDStr := strconv.FormatInt(groupID, 10)
	_, err := s.cacheRepo.GetGroup(groupIDStr)
	if err != nil {
		// Group is not activated
		err := s.sendGroupMessage(groupID, "❌ Group is not activated. Use /a to activate the group first.")
		return 0, false, err
	}

	// Validate URL format
	urlRegex := regexp.MustCompile(core.URLRegexPattern)
	if !urlRegex.MatchString(link) {
		err := s.sendGroupMessage(groupID, "❌ Invalid URL format")
		return 0, false, err
	}

	// Check against supported patterns
	if !s.isSupportedLink(link) {
		// Links that match no supported pattern are ignored silently.
		return 0, false, nil
	}

	// Send confirmation that processing started, get message ID for later updates
	messageID, err := s.botRepo.SendGroupMessageWithID(groupID, "⏳ Скачивание видео...")
	if err != nil {
		return 0, false, err
	}
	return messageID, true, nil
}

func (s *BotService) HandleMediaUploadStarted(groupID int64, messageID int) error {
	return s.botRepo.UpdateGroupMessage(groupID, messageID, "📤 Отправка в Telegram...")
}

func (s *BotService) HandleMediaProcessSuccess(groupID int64, messageID int) error {
	// Delete the status message - the video itself is the success indicator
	return s.botRepo.DeleteGroupMessage(groupID, messageID)
}

func (s *BotService) HandleMediaProcessFailure(groupID int64, messageID int, errorMessage string) error {
	// Update the status message with error details
	message := fmt.Sprintf("❌ Ошибка: %s", errorMessage)
	return s.botRepo.UpdateGroupMessage(groupID, messageID, message)
}

func (s *BotService) sendDirectMessage(userID int64, message string) error {
	return s.botRepo.SendDirectMessage(userID, message)
}

const (
	inlinePlaceholderTitle  = "Download"
	inlineCachedResultTitle = "Cached"
)

// isSupportedLink reports whether link matches at least one configured supported pattern.
// Patterns that fail to compile are skipped.
func (s *BotService) isSupportedLink(link string) bool {
	for _, linkPattern := range s.environment.CommandConfiguration.SupportedLinks {
		matched, err := regexp.MatchString(linkPattern.Pattern, link)
		if err != nil {
			continue
		}
		if matched {
			return true
		}
	}
	return false
}

// isValidInlineLink reports whether link is a well-formed URL that matches a supported pattern.
func (s *BotService) isValidInlineLink(link string) bool {
	matched, err := regexp.MatchString(core.URLRegexPattern, link)
	if err != nil || !matched {
		return false
	}
	return s.isSupportedLink(link)
}

// inlineAccessAllowed checks the cache chat, the user and the link for an inline request.
func (s *BotService) inlineAccessAllowed(userName string, link string) bool {
	if _, ok := core.CacheChatID(s.environment); !ok {
		return false
	}
	if strings.TrimSpace(userName) == "" {
		return false
	}
	isAdmin, err := s.botRepo.IsAdmin(userName)
	if err != nil {
		s.logger.Warn("inline: admin check failed: " + err.Error())
		return false
	}
	if !isAdmin {
		return false
	}
	return s.isValidInlineLink(link)
}

func (s *BotService) cachedResultKind(kind entity.CachedMediaKind) entity.InlineResultKind {
	if kind == entity.CachedMediaKindPhoto {
		return entity.InlineResultKindCachedPhoto
	}
	return entity.InlineResultKindCachedVideo
}

func (s *BotService) HandleInlineQuery(queryID string, userName string, link string) error {
	if !s.inlineAccessAllowed(userName, link) {
		return s.botRepo.AnswerInlineQuery(queryID, []entity.InlineResult{})
	}

	norm := core.NormalizeLink(link)
	row, err := s.mediaCacheRepo.FindByLink(norm, core.MediaCacheTTL)
	if err == nil && row != nil {
		return s.botRepo.AnswerInlineQuery(queryID, []entity.InlineResult{{
			ID:     core.InlineResultID(core.InlineResultCachedPrefix, norm),
			Kind:   s.cachedResultKind(row.Kind),
			Title:  inlineCachedResultTitle,
			FileID: row.FileID,
		}})
	}
	if err != nil && !errors.Is(err, repository.ErrMediaCacheMiss) {
		s.logger.Warn("inline: cache lookup failed: " + err.Error())
	}

	return s.botRepo.AnswerInlineQuery(queryID, []entity.InlineResult{{
		ID:          core.InlineResultID(core.InlineResultPlaceholderPrefix, norm),
		Kind:        entity.InlineResultKindPlaceholder,
		Title:       inlinePlaceholderTitle,
		Description: link,
		Text:        core.InlinePlaceholderText,
		Link:        link,
	}})
}

func (s *BotService) HandleInlineResultChosen(resultID string, inlineMessageID string, userName string, link string) (canProcess bool, err error) {
	if inlineMessageID == "" {
		return false, nil
	}
	if !strings.HasPrefix(resultID, core.InlineResultPlaceholderPrefix) {
		s.logger.Warn("inline: result rejected")
		return false, nil
	}
	if !s.inlineAccessAllowed(userName, link) {
		s.logger.Warn("inline: result rejected")
		return false, nil
	}

	norm := core.NormalizeLink(link)
	row, findErr := s.mediaCacheRepo.FindByLink(norm, core.MediaCacheTTL)
	if findErr == nil && row != nil {
		if editErr := s.botRepo.EditInlineMedia(inlineMessageID, entity.InlineMedia{FileID: row.FileID, Kind: row.Kind}); editErr == nil {
			return false, nil
		}
		s.logger.Warn("inline: cached edit failed, falling back to download")
		if delErr := s.mediaCacheRepo.DeleteByLink(norm); delErr != nil {
			s.logger.Warn("inline: stale cache delete failed: " + delErr.Error())
		}
		return true, nil
	}
	if findErr != nil && !errors.Is(findErr, repository.ErrMediaCacheMiss) {
		s.logger.Warn("inline: cache lookup failed: " + findErr.Error())
	}
	return true, nil
}

func (s *BotService) HandleInlineMediaReady(inlineMessageID string, link string, fileID string, kind entity.CachedMediaKind) error {
	norm := core.NormalizeLink(link)
	if err := s.mediaCacheRepo.Save(&entity.CachedMedia{Link: norm, FileID: fileID, Kind: kind}); err != nil {
		s.logger.Warn("inline: media cache save failed: " + err.Error())
	}

	editErr := s.botRepo.EditInlineMedia(inlineMessageID, entity.InlineMedia{FileID: fileID, Kind: kind})
	if editErr != nil {
		if textErr := s.botRepo.EditInlineText(inlineMessageID, core.InlineErrEditFailed); textErr != nil {
			s.logger.Warn("inline: error text edit failed")
		}
		return editErr
	}
	return nil
}

func (s *BotService) HandleInlineMediaFailure(inlineMessageID string, errorMessage string) error {
	return s.botRepo.EditInlineText(inlineMessageID, "❌ "+errorMessage)
}
