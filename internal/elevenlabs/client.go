package elevenlabs

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/elevenlabs/elevenlabs-go/agents"
	elevenlabsclient "github.com/elevenlabs/elevenlabs-go/client"
	"github.com/elevenlabs/elevenlabs-go/option"
	"github.com/elevenlabs/elevenlabs-go/types"
	elwebhooks "github.com/elevenlabs/elevenlabs-go/webhooks"
)

// OutboundCallRequest describes a single Twilio outbound call dispatched through ElevenLabs.
type OutboundCallRequest struct {
	AgentID          string
	PhoneNumberID    string
	ToNumber         string
	UserID           string
	DynamicVariables map[string]any
}

// OutboundCallResult captures the identifiers returned by ElevenLabs after placing a Twilio call.
type OutboundCallResult struct {
	Success        bool
	Message        string
	ConversationID string
	CallSID        string
}

// OutboundCaller abstracts the ElevenLabs Twilio outbound API for offline testing.
type OutboundCaller interface {
	PlaceTwilioOutboundCall(ctx context.Context, req OutboundCallRequest) (OutboundCallResult, error)
}

// SDKClient wraps the official github.com/elevenlabs/elevenlabs-go client.
type SDKClient struct {
	client *elevenlabsclient.Client
}

// NewSDKClient builds an ElevenLabs API client configured with baseURL, apiKey, and timeout.
func NewSDKClient(apiKey, baseURL string, httpClient *http.Client) *SDKClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	opts := []option.RequestOption{
		option.WithHTTPClient(httpClient),
	}
	if apiKey != "" {
		opts = append(opts, option.WithApiKey(&apiKey))
	}
	if baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	return &SDKClient{
		client: elevenlabsclient.NewClient(opts...),
	}
}

// PlaceTwilioOutboundCall initiates a single HIPAA-safe outbound Twilio call (recording disabled by default).
func (c *SDKClient) PlaceTwilioOutboundCall(
	ctx context.Context,
	req OutboundCallRequest,
) (OutboundCallResult, error) {
	recordingDisabled := false
	body := &agents.BodyHandleAnOutboundCallViaTwilioV1ConvaiTwilioOutboundCallPost{
		AgentId:              req.AgentID,
		AgentPhoneNumberId:   req.PhoneNumberID,
		ToNumber:             req.ToNumber,
		CallRecordingEnabled: &recordingDisabled,
		ConversationInitiationClientData: &types.ConversationInitiationClientDataRequestInput{
			UserId:           &req.UserID,
			DynamicVariables: req.DynamicVariables,
		},
	}

	resp, err := c.client.Agents.Twilio.OutboundCall(ctx, body)
	if err != nil {
		return OutboundCallResult{}, fmt.Errorf("elevenlabs twilio outbound call: %w", err)
	}

	res := OutboundCallResult{
		Success: resp.Success,
		Message: resp.Message,
	}
	if resp.ConversationId != nil {
		res.ConversationID = *resp.ConversationId
	}
	if resp.CallSid != nil {
		res.CallSID = *resp.CallSid
	}
	return res, nil
}

// VerifyWebhookEvent validates ElevenLabs-Signature (HMAC-SHA256 + timestamp tolerance) via the official Go SDK.
func VerifyWebhookEvent(rawBody []byte, sigHeader, secret string) (map[string]any, error) {
	event, err := elwebhooks.ConstructEvent(rawBody, sigHeader, secret)
	if err != nil {
		return nil, fmt.Errorf("verify elevenlabs webhook signature: %w", err)
	}
	return event, nil
}

// SignWebhookPayload produces an ElevenLabs-Signature header ("t=<unix>,v0=<hex>") for tests and offline simulation.
func SignWebhookPayload(rawBody []byte, secret string, ts time.Time) string {
	unix := ts.UTC().Unix()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d.", unix)
	_, _ = mac.Write(rawBody)
	sig := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("t=%d,v0=%s", unix, sig)
}
