package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/abn/relay/internal/api/gen"
	"github.com/abn/relay/internal/protocol"
)

func scheduleOutputToModel(s protocol.ScheduleOutput) gen.Schedule {
	return gen.Schedule{
		ApplicationName:   s.ApplicationName,
		AutomaticBackfill: s.AutomaticBackfill,
		Context:           s.Context,
		CronExpression:    s.Schedule,
		CronTimezone:      s.CronTimezone,
		LastFiredAt:       parseTimeString(s.LastFiredAt),
		ObjectId:          s.ObjectID,
		ObjectName:        s.ObjectName,
		QueueName:         s.QueueName,
		QueuePartitionKey: s.QueuePartitionKey,
		ScheduleId:        s.ScheduleID,
		ScheduleName:      s.ScheduleName,
		Status:            s.Status,
		WorkflowClass:     s.WorkflowClassName,
		WorkflowName:      s.WorkflowName,
	}
}

// ListSchedules lists all schedules for an application with optional filters.
func (s *Server) ListSchedules(ctx context.Context, request gen.ListSchedulesRequestObject) (gen.ListSchedulesResponseObject, error) {
	req := &protocol.ListSchedulesRequest{
		Envelope: protocol.Envelope{
			Type:      protocol.MessageTypeListSchedules,
			RequestID: newRequestID(),
		},
		Body: protocol.ListSchedulesRequestBody{
			ApplicationName: protocol.StringOrList{request.AppName},
			LoadContext:     request.Params.LoadContext,
		},
	}
	if request.Params.Status != nil {
		req.Body.Status = protocol.StringOrList{*request.Params.Status}
	}
	if request.Params.WorkflowName != nil {
		req.Body.WorkflowName = protocol.StringOrList{*request.Params.WorkflowName}
	}
	if request.Params.ScheduleNamePrefix != nil {
		req.Body.ScheduleNamePrefix = protocol.StringOrList{*request.Params.ScheduleNamePrefix}
	}

	respMsg, err := s.router.Dispatch(ctx, request.OrgName, request.AppName, req)
	if err != nil {
		status, errModel := RouterErrorToModel(err)
		return gen.ListSchedulesdefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	resp, ok := respMsg.(*protocol.ListSchedulesResponse)
	if !ok {
		return gen.ListSchedulesdefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       MakeErrorModel(http.StatusInternalServerError, "Internal Server Error", "unexpected response type from router"),
		}, nil
	}

	if resp.ErrorMessage != nil && *resp.ErrorMessage != "" {
		status, errModel := handleEnvelopeError(resp.ErrorMessage)
		return gen.ListSchedulesdefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	schedules := make([]gen.Schedule, 0, len(resp.Output))
	for _, sched := range resp.Output {
		schedules = append(schedules, scheduleOutputToModel(sched))
	}

	return gen.ListSchedules200JSONResponse(schedules), nil
}

// GetSchedule retrieves a single schedule by name.
func (s *Server) GetSchedule(ctx context.Context, request gen.GetScheduleRequestObject) (gen.GetScheduleResponseObject, error) {
	req := &protocol.GetScheduleRequest{
		Envelope: protocol.Envelope{
			Type:      protocol.MessageTypeGetSchedule,
			RequestID: newRequestID(),
		},
		ScheduleName: request.ScheduleName,
	}

	respMsg, err := s.router.Dispatch(ctx, request.OrgName, request.AppName, req)
	if err != nil {
		status, errModel := RouterErrorToModel(err)
		return gen.GetScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	resp, ok := respMsg.(*protocol.GetScheduleResponse)
	if !ok {
		return gen.GetScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       MakeErrorModel(http.StatusInternalServerError, "Internal Server Error", "unexpected response type from router"),
		}, nil
	}

	if resp.ErrorMessage != nil && *resp.ErrorMessage != "" {
		status, errModel := handleEnvelopeError(resp.ErrorMessage)
		return gen.GetScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	if resp.Output == nil {
		return gen.GetScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusNotFound,
			Body:       MakeErrorModel(http.StatusNotFound, "Schedule not found", fmt.Sprintf("schedule %q not found", request.ScheduleName)),
		}, nil
	}

	return gen.GetSchedule200JSONResponse(scheduleOutputToModel(*resp.Output)), nil
}

// PauseSchedule pauses an active schedule.
func (s *Server) PauseSchedule(ctx context.Context, request gen.PauseScheduleRequestObject) (gen.PauseScheduleResponseObject, error) {
	req := &protocol.PauseScheduleRequest{
		Envelope: protocol.Envelope{
			Type:      protocol.MessageTypePauseSchedule,
			RequestID: newRequestID(),
		},
		ScheduleName: request.ScheduleName,
	}

	respMsg, err := s.router.Dispatch(ctx, request.OrgName, request.AppName, req)
	if err != nil {
		status, errModel := RouterErrorToModel(err)
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpSchedulePause, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.PauseScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	resp, ok := respMsg.(*protocol.PauseScheduleResponse)
	if !ok {
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpSchedulePause, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.PauseScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       MakeErrorModel(http.StatusInternalServerError, "Internal Server Error", "unexpected response type from router"),
		}, nil
	}

	if resp.ErrorMessage != nil && *resp.ErrorMessage != "" {
		status, errModel := handleEnvelopeError(resp.ErrorMessage)
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpSchedulePause, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.PauseScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	if !resp.Success {
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpSchedulePause, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.PauseScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusBadRequest,
			Body:       MakeErrorModel(http.StatusBadRequest, "Schedule Pause Failed", "failed to pause schedule"),
		}, nil
	}

	s.auditOperation(ctx, request.OrgName, request.AppName, auditOpSchedulePause, auditStatusSuccess, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
	return gen.PauseSchedule204Response{}, nil
}

// ResumeSchedule resumes a paused schedule.
func (s *Server) ResumeSchedule(ctx context.Context, request gen.ResumeScheduleRequestObject) (gen.ResumeScheduleResponseObject, error) {
	req := &protocol.ResumeScheduleRequest{
		Envelope: protocol.Envelope{
			Type:      protocol.MessageTypeResumeSchedule,
			RequestID: newRequestID(),
		},
		ScheduleName: request.ScheduleName,
	}

	respMsg, err := s.router.Dispatch(ctx, request.OrgName, request.AppName, req)
	if err != nil {
		status, errModel := RouterErrorToModel(err)
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleResume, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.ResumeScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	resp, ok := respMsg.(*protocol.ResumeScheduleResponse)
	if !ok {
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleResume, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.ResumeScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       MakeErrorModel(http.StatusInternalServerError, "Internal Server Error", "unexpected response type from router"),
		}, nil
	}

	if resp.ErrorMessage != nil && *resp.ErrorMessage != "" {
		status, errModel := handleEnvelopeError(resp.ErrorMessage)
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleResume, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.ResumeScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	if !resp.Success {
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleResume, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.ResumeScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusBadRequest,
			Body:       MakeErrorModel(http.StatusBadRequest, "Schedule Resume Failed", "failed to resume schedule"),
		}, nil
	}

	s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleResume, auditStatusSuccess, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
	return gen.ResumeSchedule204Response{}, nil
}

// TriggerSchedule manually triggers an immediate execution of a schedule.
func (s *Server) TriggerSchedule(ctx context.Context, request gen.TriggerScheduleRequestObject) (gen.TriggerScheduleResponseObject, error) {
	req := &protocol.TriggerScheduleRequest{
		Envelope: protocol.Envelope{
			Type:      protocol.MessageTypeTriggerSchedule,
			RequestID: newRequestID(),
		},
		ScheduleName: request.ScheduleName,
	}

	respMsg, err := s.router.Dispatch(ctx, request.OrgName, request.AppName, req)
	if err != nil {
		status, errModel := RouterErrorToModel(err)
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleTrigger, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.TriggerScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	resp, ok := respMsg.(*protocol.TriggerScheduleResponse)
	if !ok {
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleTrigger, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.TriggerScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       MakeErrorModel(http.StatusInternalServerError, "Internal Server Error", "unexpected response type from router"),
		}, nil
	}

	if resp.ErrorMessage != nil && *resp.ErrorMessage != "" {
		status, errModel := handleEnvelopeError(resp.ErrorMessage)
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleTrigger, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.TriggerScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	var wfID string
	if resp.WorkflowID != nil {
		wfID = *resp.WorkflowID
	}
	if wfID == "" {
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleTrigger, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.TriggerScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusBadRequest,
			Body:       MakeErrorModel(http.StatusBadRequest, "Trigger Schedule Failed", "no workflow id returned for triggered schedule"),
		}, nil
	}

	s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleTrigger, auditStatusSuccess, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
	loc := fmt.Sprintf("/v2/orgs/%s/apps/%s/workflows/%s", request.OrgName, request.AppName, wfID)
	return gen.TriggerSchedule201JSONResponse{
		Body: gen.TriggerOutputBody{
			WorkflowId: wfID,
		},
		Headers: gen.TriggerSchedule201ResponseHeaders{
			Location: &loc,
		},
	}, nil
}

// BackfillSchedule triggers backfill workflow runs for a schedule across a time window.
func (s *Server) BackfillSchedule(ctx context.Context, request gen.BackfillScheduleRequestObject) (gen.BackfillScheduleResponseObject, error) {
	if request.Body == nil {
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleBackfill, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.BackfillScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusBadRequest,
			Body:       MakeErrorModel(http.StatusBadRequest, "Invalid Request", "request body is required"),
		}, nil
	}

	req := &protocol.BackfillScheduleRequest{
		Envelope: protocol.Envelope{
			Type:      protocol.MessageTypeBackfillSchedule,
			RequestID: newRequestID(),
		},
		ScheduleName: request.ScheduleName,
		Start:        request.Body.StartTime.Format(time.RFC3339),
		End:          request.Body.EndTime.Format(time.RFC3339),
	}

	respMsg, err := s.router.Dispatch(ctx, request.OrgName, request.AppName, req)
	if err != nil {
		status, errModel := RouterErrorToModel(err)
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleBackfill, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.BackfillScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	resp, ok := respMsg.(*protocol.BackfillScheduleResponse)
	if !ok {
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleBackfill, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.BackfillScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: http.StatusInternalServerError,
			Body:       MakeErrorModel(http.StatusInternalServerError, "Internal Server Error", "unexpected response type from router"),
		}, nil
	}

	if resp.ErrorMessage != nil && *resp.ErrorMessage != "" {
		status, errModel := handleEnvelopeError(resp.ErrorMessage)
		s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleBackfill, auditStatusFailure, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
		return gen.BackfillScheduledefaultApplicationProblemPlusJSONResponse{
			StatusCode: status,
			Body:       errModel,
		}, nil
	}

	s.auditOperation(ctx, request.OrgName, request.AppName, auditOpScheduleBackfill, auditStatusSuccess, string(gen.AuditTargetTypeSchedule), request.ScheduleName, nil)
	ids := resp.WorkflowIDs
	if ids == nil {
		ids = []string{}
	}

	return gen.BackfillSchedule200JSONResponse{
		WorkflowIds: ids,
	}, nil
}
