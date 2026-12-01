package controller

import (
	"fmt"
	"tg-downloader/src/core/logger"
	"tg-downloader/src/features/bot/domain/entity"
	"tg-downloader/src/features/bot/domain/service"
	mediaEntity "tg-downloader/src/features/media/domain/entity"
	mediaService "tg-downloader/src/features/media/domain/service"
)

type IBotController interface {
	Initialize()
	Dispose()
}

type BotController struct {
	service      service.IBotService
	mediaService mediaService.IMediaService
	logger       *logger.Logger
}

// NewBotController creates a new BotController with all required dependencies.
// The logger parameter allows dynamic control of logging behavior throughout event processing.
func NewBotController(service service.IBotService, mediaService mediaService.IMediaService, logger *logger.Logger) *BotController {
	controller := &BotController{
		service:      service,
		mediaService: mediaService,
		logger:       logger,
	}

	return controller
}

func (c *BotController) Initialize() {
	go c.mediaService.StartWorkers()
	go c.processEvents()
	go c.processMediaEvents()
}

func (c *BotController) Dispose() {
	c.mediaService.StopWorkers()
}

func (c *BotController) processEvents() {
	events := c.service.GetBotEvents()

	for event := range events {
		go c.handleEvent(event)
	}
}

func (c *BotController) handleEvent(event entity.BotEvent) {
	c.updateCommands(event)
	c.handleBusinessLogic(event)
}

func (c *BotController) updateCommands(event entity.BotEvent) {
	switch e := event.(type) {
	case entity.DirectGetBotCommands, entity.GetServerLoad, entity.GetAllGroups, entity.DeleteGroup, entity.ErrorDirect, entity.GetResource:
		c.updateDirectCommands(e)
	case entity.GroupGetBotCommands, entity.ActivateGroup, entity.DeactivateGroup, entity.ErrorGroup:
		c.updateGroupCommands(e)
	case entity.IgnoreCommand:
		if e.GroupID == 0 {
			c.updateDirectCommands(e)
		} else {
			c.updateGroupCommands(e)
		}
	}
}

func (c *BotController) updateDirectCommands(event entity.BotEvent) {
	switch e := event.(type) {
	case entity.DirectGetBotCommands:
		c.service.UpdateCommandsForUser(e.UserID, e.UserName)
	case entity.GetServerLoad:
		c.service.UpdateCommandsForUser(e.UserID, e.UserName)
	case entity.GetAllGroups:
		c.service.UpdateCommandsForUser(e.UserID, e.UserName)
	case entity.DeleteGroup:
		c.service.UpdateCommandsForUser(e.UserID, e.UserName)
	case entity.IgnoreCommand:
		c.service.UpdateCommandsForUser(e.UserID, e.UserName)
	}
}

func (c *BotController) updateGroupCommands(event entity.BotEvent) {
	switch e := event.(type) {
	case entity.GroupGetBotCommands:
		c.service.UpdateCommandsForGroupUser(e.GroupID, e.UserID, e.UserName)
	case entity.ActivateGroup:
		c.service.UpdateCommandsForGroupUser(e.GroupID, e.UserID, e.UserName)
	case entity.DeactivateGroup:
		c.service.UpdateCommandsForGroupUser(e.GroupID, e.UserID, e.UserName)
	case entity.IgnoreCommand:
		c.service.UpdateCommandsForGroupUser(e.GroupID, e.UserID, e.UserName)
	}
}

func (c *BotController) handleBusinessLogic(event entity.BotEvent) {
	switch e := event.(type) {
	case entity.ActivateGroup:
		c.service.ActivateGroup(e.GroupID, e.UserID, e.UserName)
	case entity.DeactivateGroup:
		c.service.DeactivateGroup(e.GroupID, e.UserID, e.UserName)
	case entity.GetServerLoad:
		c.service.GetServerLoad(e.UserID, e.UserName)
	case entity.GetAllGroups:
		c.service.GetAllGroups(e.UserID, e.UserName)
	case entity.DeleteGroup:
		c.service.DeleteGroup(e.GroupID, e.UserID, e.UserName)
	case entity.StartBot:
		c.service.GetDirectCommands(e.UserID, e.UserName)
	case entity.GetResource:
		if c.mediaService.IsTaskExistsForGroup(e.Link, e.GroupID) {
			return // This group is already downloading this link, skip duplicate
		}
		messageID, canProcess, err := c.service.LoadResource(e.GroupID, e.Link)
		if err != nil {
			// Error already handled by service (message sent to user)
			return
		}
		if canProcess {
			// Start media processing with status message ID for updates
			c.mediaService.ProcessMedia(e.Link, e.GroupID, messageID)
		}
	case entity.DirectGetBotCommands:
		c.service.GetDirectCommands(e.UserID, e.UserName)
	case entity.GroupGetBotCommands:
		c.service.GetGroupCommands(e.GroupID, e.UserID, e.UserName)
	case entity.ErrorDirect:
		c.service.HandleDirectError(e.UserID, e.UserName, e.Message)
	case entity.ErrorGroup:
		c.service.HandleGroupError(e.GroupID, e.Message)
	case entity.IgnoreCommand:
		// Do nothing for ignored commands
	case entity.InlineQueryReceived:
		c.logger.Debug("Received inline query event")
		err := c.service.HandleInlineQuery(e.QueryID, e.UserName, e.Link)
		if err != nil {
			c.logger.Error(fmt.Sprintf("HandleInlineQuery failed: %v", err))
		}
	case entity.InlineResultChosen:
		c.logger.Debug("Received inline result chosen event")
		canProcess, err := c.service.HandleInlineResultChosen(e.ResultID, e.InlineMessageID, e.UserName, e.Link)
		if err != nil {
			c.logger.Error(fmt.Sprintf("HandleInlineResultChosen failed: %v", err))
			return
		}
		if !canProcess {
			return
		}
		// Runs synchronously: every event is already handled in its own goroutine.
		err = c.mediaService.ProcessInlineMedia(e.Link, e.InlineMessageID)
		if err != nil {
			c.logger.Error(fmt.Sprintf("ProcessInlineMedia failed: %v", err))
			failureErr := c.service.HandleInlineMediaFailure(e.InlineMessageID, err.Error())
			if failureErr != nil {
				c.logger.Error(fmt.Sprintf("HandleInlineMediaFailure failed: %v", failureErr))
			}
		}
	default:
		// Unknown event type - log it but don't crash
		_ = e
	}
}

func (c *BotController) processMediaEvents() {
	mediaEvents := c.mediaService.GetMediaEvents()

	for event := range mediaEvents {
		go c.handleMediaEvent(event)
	}
}

func (c *BotController) handleMediaEvent(event mediaEntity.MediaEvent) {
	switch e := event.(type) {
	case mediaEntity.MediaUploadStarted:
		c.logger.Debug(fmt.Sprintf("Received upload started event for group %d, messageID=%d", e.GroupID, e.MessageID))
		err := c.service.HandleMediaUploadStarted(e.GroupID, e.MessageID)
		if err != nil {
			c.logger.Error(fmt.Sprintf("HandleMediaUploadStarted failed: %v", err))
		} else {
			c.logger.Debug("HandleMediaUploadStarted completed successfully")
		}
	case mediaEntity.MediaProcessSuccess:
		c.logger.Debug(fmt.Sprintf("Received media success event for group %d, messageID=%d", e.GroupID, e.MessageID))
		err := c.service.HandleMediaProcessSuccess(e.GroupID, e.MessageID)
		if err != nil {
			c.logger.Error(fmt.Sprintf("HandleMediaProcessSuccess failed: %v", err))
		} else {
			c.logger.Debug("HandleMediaProcessSuccess completed successfully")
		}
	case mediaEntity.MediaProcessFailure:
		c.logger.Debug(fmt.Sprintf("Received media failure event for group %d, messageID=%d, error=%s", e.GroupID, e.MessageID, e.ErrorMessage))
		err := c.service.HandleMediaProcessFailure(e.GroupID, e.MessageID, e.ErrorMessage)
		if err != nil {
			c.logger.Error(fmt.Sprintf("HandleMediaProcessFailure failed: %v", err))
		} else {
			c.logger.Debug("HandleMediaProcessFailure completed successfully")
		}
	case mediaEntity.MediaInlineReady:
		c.logger.Debug("Received inline media ready event")
		err := c.service.HandleInlineMediaReady(e.InlineMessageID, e.Link, e.FileID, entity.CachedMediaKind(e.Kind))
		if err != nil {
			c.logger.Error(fmt.Sprintf("HandleInlineMediaReady failed: %v", err))
		} else {
			c.logger.Debug("HandleInlineMediaReady completed successfully")
		}
	case mediaEntity.MediaInlineFailure:
		c.logger.Debug("Received inline media failure event")
		err := c.service.HandleInlineMediaFailure(e.InlineMessageID, e.ErrorMessage)
		if err != nil {
			c.logger.Error(fmt.Sprintf("HandleInlineMediaFailure failed: %v", err))
		} else {
			c.logger.Debug("HandleInlineMediaFailure completed successfully")
		}
	default:
		c.logger.Warn(fmt.Sprintf("Unknown media event type: %T", e))
	}
}
