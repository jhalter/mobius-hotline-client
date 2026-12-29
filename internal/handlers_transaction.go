package internal

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// ignoredErrorMessages contains error messages from servers that should be
// silently ignored rather than displayed to the user. This helps filter out
// annoying non-standard messages from servers.
var ignoredErrorMessages = []string{
	"Uh, no.",
}

// checkTransactionError checks if a transaction has an error response and sends
// an error message to the UI if one exists.
// Returns true if an error was found, false otherwise.
func (m *Model) checkTransactionError(ctx context.Context, t *hotline.Transaction) bool {
	if t.ErrorCode != 0 {
		errorText := strings.ReplaceAll(hotlineText(t.Field(hotline.FieldError).Data), "\r", "\n")

		// Check if this error should be ignored
		for _, ignored := range ignoredErrorMessages {
			if errorText == ignored {
				return true // Error exists but is ignored
			}
		}

		m.send(SessionMsg{
			SessionID: getSessionIDFromContext(ctx),
			Msg:       errorMsg{text: errorText},
		})
		return true
	}
	return false
}

// HandleKeepAlive ignores the reply to a keepalive, including an error from
// a server that doesn't take it.
func (m *Model) HandleKeepAlive(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	return res, err
}

// HandleDisconnectMsg handles the server disconnecting us. It keeps what the
// server says for the user and closes the connection.
func (m *Model) HandleDisconnectMsg(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	text := strings.ReplaceAll(hotlineText(t.Field(hotline.FieldData).Data), "\r", "\n")
	if strings.TrimSpace(text) == "" {
		text = "You have been disconnected."
	}
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       serverDisconnectMsg{text: text},
	})
	return nil, c.Close()
}

// serverMsgRefused is the option of a server message that says the user it is
// from takes no private messages, or no private chats.
const serverMsgRefused = 2

func (m *Model) HandleTranServerMsg(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	now := time.Now().Format(time.RFC850)

	msg := strings.ReplaceAll(hotlineText(t.Field(hotline.FieldData).Data), "\r", "\n")
	from := hotlineText(t.Field(hotline.FieldUserName).Data)
	userID := fieldClientID(t.Field(hotline.FieldUserID))
	refused := fieldUint16(t.Field(hotline.FieldOptions)) == serverMsgRefused
	broadcast := t.Type == hotline.TranUserBroadcast

	// Send message to Bubble Tea program to update the originating session.
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       serverMsgMsg{from: from, userID: userID, text: msg, time: now, refused: refused, broadcast: broadcast},
	})

	return res, err
}

// HandleUserBroadcast handles a message to everyone on the server. Hotline
// 1.9.1 passes these on as they were sent; Mobius sends a server message.
func (m *Model) HandleUserBroadcast(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if t.IsReply {
		return res, err
	}
	return m.HandleTranServerMsg(ctx, c, t)
}

func (m *Model) HandleGetFileNameList(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkPanelRefused(ctx, t) {
		return nil, nil
	}

	var files []hotline.FileNameWithInfo
	var sizes map[int]int64
	for i, f := range t.Fields {
		if f.Type != hotline.FieldFileNameWithInfo {
			continue
		}
		const fileInfoHeaderSize = 20
		if len(f.Data) < fileInfoHeaderSize {
			continue
		}
		nameSize := int(binary.BigEndian.Uint16(f.Data[18:20]))
		if nameSize > len(f.Data)-fileInfoHeaderSize {
			continue
		}

		var fn hotline.FileNameWithInfo
		if parseErr := fn.UnmarshalBinary(f.Data); parseErr != nil {
			continue
		}
		// A size belongs only to the entry immediately before it.
		if largeFiles(c) && i+1 < len(t.Fields) && t.Fields[i+1].Type == hotline.FieldFileSize64 {
			n, err := size64(t.Fields[i+1].Data)
			if err != nil {
				m.refusePanel(ctx, t, err.Error())
				return nil, err
			}
			if sizes == nil {
				sizes = make(map[int]int64)
			}
			sizes[len(files)] = n
		}
		files = append(files, fn)
	}

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       filesMsg{txID: t.ID, files: files, sizes: sizes},
	})

	return res, err
}

func (m *Model) TranGetMsgs(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkPanelRefused(ctx, t) {
		return nil, nil
	}

	messageBoardText := hotlineText(t.Field(hotline.FieldData).Data)
	messageBoardText = strings.ReplaceAll(messageBoardText, "\r", "\n")

	// Send message to Bubble Tea program to update UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       messageBoardMsg{txID: t.ID, text: messageBoardText},
	})

	return res, err
}

func (m *Model) HandleNotifyChangeUser(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: userChangedMsg{user: parseNotifiedUser(t)}})
	return res, err
}

// fieldUint16 reads a field that holds a 16-bit value, which servers send as 2 or 4 bytes. Any
// other length reads as 0.
func fieldUint16(f *hotline.Field) uint16 {
	v, err := f.DecodeUint32()
	if err != nil {
		return 0
	}
	return uint16(v)
}

// fieldClientID reads a user ID from the first two bytes of a field. A shorter field reads as 0.
func fieldClientID(f *hotline.Field) hotline.ClientID {
	if f == nil || len(f.Data) < 2 {
		return 0
	}
	return hotline.ClientID(binary.BigEndian.Uint16(f.Data))
}

// parseNotifiedUser reads the user a change notification describes, from its
// user ID, name, icon and flags fields.
func parseNotifiedUser(t *hotline.Transaction) hotline.User {
	var user hotline.User
	user.ID = fieldClientID(t.Field(hotline.FieldUserID))
	if nameField := t.Field(hotline.FieldUserName); nameField != nil {
		user.Name = hotlineText(nameField.Data)
	}
	if iconField := t.Field(hotline.FieldUserIconID); iconField != nil {
		user.Icon = fieldUint16(iconField)
	}
	if flagsField := t.Field(hotline.FieldUserFlags); flagsField != nil {
		user.Flags = hotline.UserFlags(fieldUint16(flagsField))
	}
	return user
}

func (m *Model) HandleNotifyDeleteUser(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	sessionID := getSessionIDFromContext(ctx)
	userID := fieldClientID(t.Field(hotline.FieldUserID))
	m.send(SessionMsg{SessionID: sessionID, Msg: userDeletedMsg{userID: userID}})

	return res, err
}

func (m *Model) HandleGetClientInfoText(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg: userInfoMsg{
			name: singleLineText(printableText(t.Field(hotline.FieldUserName).Data)),
			text: printableText(t.Field(hotline.FieldData).Data),
		},
	})
	return nil, nil
}

func (m *Model) HandleClientGetUserNameList(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	users, err := parseUsersWithInfo(t.Fields)
	if err != nil {
		return res, err
	}

	// Send message to Bubble Tea program to update UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       userListMsg{users: users},
	})

	return res, nil
}

// parseUsersWithInfo reads the user records in a transaction's "user name
// with info" fields. A truncated record fails the whole list.
func parseUsersWithInfo(fields []hotline.Field) ([]hotline.User, error) {
	var users []hotline.User
	for _, field := range fields {
		if field.Type != hotline.FieldUsernameWithInfo {
			continue
		}
		if len(field.Data) < 8 {
			return nil, fmt.Errorf("unable to read user data: header is %d bytes, want at least 8", len(field.Data))
		}
		nameSize := int(binary.BigEndian.Uint16(field.Data[6:8]))
		if nameSize > len(field.Data)-8 {
			return nil, fmt.Errorf("unable to read user data: name length %d exceeds remaining payload %d", nameSize, len(field.Data)-8)
		}

		var user hotline.User
		if err := user.UnmarshalBinary(field.Data); err != nil {
			return nil, fmt.Errorf("unable to read user data: %w", err)
		}
		user.Name = hotlineText([]byte(user.Name))
		users = append(users, user)
	}
	return users, nil
}

func (m *Model) HandleClientChatMsg(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	chatID, ok := transactionChatID(t)
	if !ok {
		m.logger.Debug("Dropped chat message with a malformed chat ID")
		return res, nil
	}
	chatText := hotlineText(t.Field(hotline.FieldData).Data)
	chatText = strings.ReplaceAll(chatText, "\r", "")
	// Send message to Bubble Tea program to update the originating session.
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       chatMsg{text: chatText, chatID: chatID},
	})

	return res, err
}

func (m *Model) HandleClientTranUserAccess(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	var access hotline.AccessBitmap
	accessField := t.Field(hotline.FieldUserAccess)
	if accessField != nil {
		copy(access[:], accessField.Data)
	}
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       userAccessMsg{access: access},
	})

	return res, err
}

func (m *Model) HandleClientTranShowAgreement(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	agreement := hotlineText(t.Field(hotline.FieldData).Data)
	agreement = strings.ReplaceAll(agreement, "\r", "\n")

	// A 1.5+ server sends this flag in place of an agreement for accounts
	// that need none, and 1.9.1 sends no text if it has no agreement; the
	// client still has to send TranAgreed.
	noAgreement := t.Field(hotline.FieldNoServerAgreement).Data
	if len(noAgreement) > 0 && noAgreement[0] == 1 || strings.TrimSpace(agreement) == "" {
		m.send(SessionMsg{
			SessionID: getSessionIDFromContext(ctx),
			Msg:       agreementMsg{none: true},
		})
		return res, err
	}

	// Show the agreement for the session that received it, even if the user
	// switches tabs before the update loop handles this message.
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       agreementMsg{text: agreement},
	})

	return res, err
}

// loginAccepted applies the server's reply to the login to a session the
// update loop has just installed, and returns the commands that ask for the
// user list and the banner. A 1.5+ server is asked once it has accepted
// TranAgreed; see holdUntilAgreed.
func (m *Model) loginAccepted(session *ServerSession, reply *hotline.Transaction) tea.Cmd {
	_, connected := m.handleServerConnectedMsg(serverConnectedMsg{
		sessionID:     session.ID,
		legacyLogin:   usesLegacyLogin(reply),
		serverVersion: loginServerVersion(reply),
	})
	return tea.Batch(
		connected,
		m.sendRequest(session, "request user list", hotline.NewTransaction(hotline.TranGetUserNameList)),
		// The banner is optional decoration; servers without one reply with
		// an error that HandleDownloadBanner ignores.
		m.sendRequest(session, "request banner", hotline.NewTransaction(hotline.TranDownloadBanner)),
	)
}

// agreementWait is how long a 1.5+ server gets to send its agreement, which
// comes right behind the reply to the login.
const agreementWait = 5 * time.Second

// waitForAgreement returns the command that sees to it that a server that
// sends no agreement, nor word that there is none, still gets TranAgreed.
func waitForAgreement(session *ServerSession) tea.Cmd {
	sessionID, client := session.ID, session.hlClient
	return tea.Tick(agreementWait, func(time.Time) tea.Msg {
		return SessionMsg{SessionID: sessionID, Msg: agreementOverdueMsg{client: client}}
	})
}

// handleAgreementOverdue accepts on the user's behalf if the server has shown
// nothing to accept: it knows neither our name nor that we are ready.
func (m *Model) handleAgreementOverdue(session *ServerSession, overdue agreementOverdueMsg) tea.Cmd {
	if session.offline || overdue.client != session.hlClient || !session.holdUntilAgreed || session.agreementSeen {
		return nil
	}
	return m.sendRequest(session, "accept server agreement", m.agreedTransaction(session))
}

// usesLegacyLogin reports whether a login reply comes from a server that
// uses the 1.2.3 login flow. Servers for 1.5 and later clients put their
// version in the reply and wait for TranAgreed before they let the user in;
// older servers reply without one and reject TranAgreed as unknown.
func usesLegacyLogin(t *hotline.Transaction) bool {
	version := t.Field(hotline.FieldVersion).Data
	switch len(version) {
	case 0:
		return true
	case 2:
		return binary.BigEndian.Uint16(version) < 150
	default:
		return false
	}
}

// checkTransferTransactionError is checkTransactionError for transfer replies:
// a rejected request also fails the task that was waiting on it.
func (m *Model) checkTransferTransactionError(ctx context.Context, t *hotline.Transaction) bool {
	if t.ErrorCode == 0 {
		return false
	}
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       transferRejectedMsg{txID: t.ID, text: hotlineText(t.Field(hotline.FieldError).Data)},
	})
	return true
}

func largeFiles(c *hotline.Client) bool {
	return c != nil && c.Capabilities()&hotline.LargeFiles != 0
}

func size64(data []byte) (int64, error) {
	if len(data) != 8 || binary.BigEndian.Uint64(data) > math.MaxInt64 {
		return 0, fmt.Errorf("invalid 64-bit download size")
	}
	return int64(binary.BigEndian.Uint64(data)), nil
}

// Prefer negotiated companions. A malformed companion must never fall back
// to the clamped legacy value.
func downloadNumber(c *hotline.Client, t *hotline.Transaction, id, wide hotline.FieldType) (int64, bool, error) {
	if largeFiles(c) {
		if data := t.Field(wide).Data; data != nil {
			n, err := size64(data)
			return n, true, err
		}
	}
	n, ok := fieldUint32(t, id)
	return int64(n), ok, nil
}

func (m *Model) HandleDownloadFolder(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (out []hotline.Transaction, err error) {
	defer func() {
		if err != nil {
			m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: transferRejectedMsg{txID: t.ID, text: err.Error()}})
		}
	}()
	if m.checkTransferTransactionError(ctx, t) {
		return nil, nil
	}

	refNumField := t.Field(hotline.FieldRefNum)
	transferSize, hasTransferSize, err := downloadNumber(c, t, hotline.FieldTransferSize, hotline.FieldTransferSize64)
	if err != nil {
		return nil, err
	}
	itemCount, hasItemCount, err := downloadNumber(c, t, hotline.FieldFolderItemCount, hotline.FieldFolderItemCount64)
	if err != nil {
		return nil, err
	}

	if refNumField == nil || len(refNumField.Data) < 4 || !hasTransferSize || !hasItemCount || itemCount > math.MaxInt || (!largeFiles(c) && itemCount > math.MaxUint16) {
		return nil, fmt.Errorf("missing required fields in folder download response")
	}

	var refNumBytes [4]byte
	copy(refNumBytes[:], refNumField.Data)
	// Servers without a download queue send no waiting count.
	waitingCount, _ := fieldUint32(t, hotline.FieldWaitingCount)

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg: folderDownloadReplyMsg{
			txID:         t.ID,
			refNum:       refNumBytes,
			transferSize: transferSize,
			largeFiles:   largeFiles(c),
			itemCount:    int(itemCount),
			waitingCount: waitingCount,
		},
	})

	return nil, nil
}

// HandleUploadFolder handles the reply to a folder upload request, which
// carries the same reference number field as a file upload reply.
func (m *Model) HandleUploadFolder(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if m.checkTransferTransactionError(ctx, t) {
		return nil, nil
	}
	if t.Field(hotline.FieldRefNum).Data == nil {
		m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: uploadReplyMsg{txID: t.ID, emptyFolder: true}})
		return nil, nil
	}
	return m.HandleUploadFile(ctx, c, t)
}

func (m *Model) HandleDownloadFile(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (out []hotline.Transaction, err error) {
	defer func() {
		if err != nil {
			m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: transferRejectedMsg{txID: t.ID, text: err.Error()}})
		}
	}()
	if m.checkTransferTransactionError(ctx, t) {
		return nil, nil
	}

	refNumField := t.Field(hotline.FieldRefNum)
	transferSize, hasTransferSize, err := downloadNumber(c, t, hotline.FieldTransferSize, hotline.FieldTransferSize64)
	if err != nil {
		return nil, err
	}
	if refNumField == nil || len(refNumField.Data) < 4 || !hasTransferSize {
		return nil, fmt.Errorf("missing required fields in download response")
	}

	// Servers before 1.5, such as 1.2.3, send no file size; the transfer
	// size stands in for it, as in other clients.
	fileSize, hasFileSize, err := downloadNumber(c, t, hotline.FieldFileSize, hotline.FieldFileSize64)
	if err != nil {
		return nil, err
	}
	// All downloads started by this client are fresh.
	if largeFiles(c) && t.Field(hotline.FieldOffset64).Data != nil {
		off, err := size64(t.Field(hotline.FieldOffset64).Data)
		if err != nil || off != 0 {
			return nil, fmt.Errorf("unexpected download offset")
		}
	}
	if !hasFileSize {
		fileSize = transferSize
	}

	var refNumBytes [4]byte
	copy(refNumBytes[:], refNumField.Data)
	// Servers without a download queue send no waiting count.
	waitingCount, _ := fieldUint32(t, hotline.FieldWaitingCount)

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg: downloadReplyMsg{
			txID:         t.ID,
			refNum:       refNumBytes,
			transferSize: transferSize,
			largeFiles:   largeFiles(c),
			fileSize:     fileSize,
			exactSize:    largeFiles(c) && t.Field(hotline.FieldFileSize64).Data != nil,
			waitingCount: waitingCount,
		},
	})

	return nil, nil
}

func (m *Model) HandleUploadFile(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if m.checkTransferTransactionError(ctx, t) {
		return nil, nil
	}

	refNumField := t.Field(hotline.FieldRefNum)
	if refNumField == nil || len(refNumField.Data) < 4 {
		m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: transferRejectedMsg{txID: t.ID, text: "Missing upload reference"}})
		return nil, fmt.Errorf("missing reference number in upload response")
	}

	var refNumBytes [4]byte
	copy(refNumBytes[:], refNumField.Data)

	// A server that has part of the file says where to go on from.
	var resume resumeOffsets
	if data := t.Field(hotline.FieldFileResumeData).Data; len(data) > 0 {
		var err error
		if resume, err = parseResumeData(data); err != nil {
			m.send(SessionMsg{
				SessionID: getSessionIDFromContext(ctx),
				Msg:       transferRejectedMsg{txID: t.ID, text: "The server's record of the unfinished upload couldn't be read."},
			})
			return nil, fmt.Errorf("upload response: %w", err)
		}
	}

	var digest *hotline.PartialDigest
	if largeFiles(c) {
		// A clamped RFLT cannot prove a resume offset. Without a usable
		// digest and exact offset send the complete file instead.
		resume = resumeOffsets{}
		n, err := size64(t.Field(hotline.FieldOffset64).Data)
		b := t.Field(hotline.FieldPartialDigest).Data
		if err == nil && n > 0 && len(b) == len(hotline.PartialDigest{}) {
			d := hotline.PartialDigest(b)
			digest = &d
			resume.data = n
		}
	}
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg: uploadReplyMsg{
			large: largeFiles(c), digest: digest,
			txID:   t.ID,
			refNum: refNumBytes,
			resume: resume,
		},
	})
	m.logger.Info("Upload transaction ID", "id", t.ID)

	return nil, nil
}

func (m *Model) HandleGetFileInfo(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	// Extract file info fields from response
	msg := fileInfoMsg{
		fileName: hotlineText(t.Field(hotline.FieldFileName).Data),
	}

	// Extract type and creator strings with nil checks
	if typeField := t.Field(hotline.FieldFileTypeString); typeField != nil {
		msg.fileTypeString = hotlineText(typeField.Data)
	}
	if creatorField := t.Field(hotline.FieldFileCreatorString); creatorField != nil {
		msg.fileCreatorString = hotlineText(creatorField.Data)
	}

	// Extract fixed-size fields
	fileTypeData := t.Field(hotline.FieldFileType).Data
	if len(fileTypeData) >= 4 {
		msg.fileType = hotline.FourCC(fileTypeData[:4])
	}

	createDateField := t.Field(hotline.FieldFileCreateDate)
	if createDateField != nil && len(createDateField.Data) >= 8 {
		copy(msg.createDate[:], createDateField.Data[:8])
	}

	modifyDateField := t.Field(hotline.FieldFileModifyDate)
	if modifyDateField != nil && len(modifyDateField.Data) >= 8 {
		copy(msg.modifyDate[:], modifyDateField.Data[:8])
	}

	// Extract optional fields
	commentField := t.Field(hotline.FieldFileComment)
	if commentField != nil && len(commentField.Data) > 0 {
		msg.comment = hotlineText(commentField.Data)
	}

	var err error
	msg.fileSize, msg.hasFileSize, err = downloadNumber(c, t, hotline.FieldFileSize, hotline.FieldFileSize64)
	if err != nil {
		return nil, err
	}

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       msg,
	})
	return nil, nil
}

func (m *Model) HandleGetNewsCatNameList(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkPanelRefused(ctx, t) {
		return nil, nil
	}

	var categories []newsItem

	// Parse category list data from transaction fields
	for _, f := range t.Fields {
		m.logger.Debug("News category list field", "fieldType", uint16(f.Type), "catlist", f.Type == hotline.FieldNewsCatListData15)
		if f.Type == hotline.FieldNewsCatListData15 {
			if validateErr := validateNewsItem(f.Data); validateErr != nil {
				m.logger.Error("Error parsing category data", "err", validateErr)
				continue
			}

			var catData hotline.NewsItem
			err = catData.UnmarshalBinary(f.Data)
			if err != nil {
				m.logger.Error("Error parsing category data", "err", err)
				continue
			}

			// Determine if this is a bundle or category
			isBundle := catData.Type == hotline.NewsBundle

			categories = append(categories, newsItem{
				name:     catData.Name,
				isBundle: isBundle,
			})
		}
	}

	// Send categories to UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       newsCategoriesMsg{txID: t.ID, categories: categories},
	})

	return res, err
}

func validateNewsItem(data []byte) error {
	// Type(2), count(2), and name length(1).
	const baseHeaderSize = 5
	if len(data) < baseHeaderSize {
		return fmt.Errorf("category list record is %d bytes, want at least %d", len(data), baseHeaderSize)
	}

	nameLengthOffset := 4
	if hotline.NewsItemType(binary.BigEndian.Uint16(data[:2])) == hotline.NewsCategory {
		// Categories include GUID(16), AddSN(4), and DeleteSN(4).
		nameLengthOffset += 24
		if len(data) <= nameLengthOffset {
			return fmt.Errorf("category list record is %d bytes, missing category metadata or name length", len(data))
		}
	}

	nameSize := int(data[nameLengthOffset])
	nameOffset := nameLengthOffset + 1
	if nameSize > len(data)-nameOffset {
		return fmt.Errorf("category name length %d exceeds remaining payload %d", nameSize, len(data)-nameOffset)
	}
	return nil
}

func (m *Model) HandleGetNewsArtNameList(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkPanelRefused(ctx, t) {
		return nil, nil
	}

	var artListData hotline.NewsArticleList
	if err := artListData.UnmarshalBinary(t.Field(hotline.FieldNewsArtListData).Data); err != nil {
		m.logger.Error("Error parsing article list data", "err", err)
		m.refusePanel(ctx, t, "The server's list of articles couldn't be read.")
		return res, err
	}

	articles := make([]newsArticleItem, 0, len(artListData.Articles))
	for _, art := range artListData.Articles {
		articles = append(articles, newsArticleItem{
			id:       art.ID,
			title:    hotlineText([]byte(art.Title)),
			poster:   hotlineText([]byte(art.Poster)),
			date:     art.TimeStamp,
			parentID: art.ParentID,
		})
	}

	// Send articles to UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       newsArticlesMsg{txID: t.ID, articles: articles},
	})

	return res, err
}

func (m *Model) HandleGetNewsArtData(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkPanelRefused(ctx, t) {
		return nil, nil
	}

	// Parse article data from transaction fields
	var article hotline.NewsArticle
	article.Title = hotlineText(t.Field(hotline.FieldNewsArtTitle).Data)
	article.Poster = hotlineText(t.Field(hotline.FieldNewsArtPoster).Data)
	article.Data = hotlineText(t.Field(hotline.FieldNewsArtData).Data)
	article.Data = strings.ReplaceAll(article.Data, "\r", "\n")

	dateField := t.Field(hotline.FieldNewsArtDate)
	if len(dateField.Data) >= 8 {
		copy(article.Date[:], dateField.Data[:8])
	}

	// Send article to UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       newsArticleDataMsg{txID: t.ID, article: article},
	})

	return res, err
}

func (m *Model) HandleNewMsg(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: newNewsMsg{}})
	return res, err
}

func (m *Model) HandleTranAgreed(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		m.send(SessionMsg{
			SessionID: getSessionIDFromContext(ctx),
			Msg:       agreeRefusedMsg{},
		})
		return nil, nil
	}

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       agreedMsg{},
	})

	return res, err
}

// fieldUint32 reads an integer field of t. Hotline integers are as wide as
// their value needs: official servers send 2 bytes when the value fits, so a
// 1.2.3 server's transfer size for a small file is 2 bytes, not 4. A value
// that does not fit in 32 bits, or a field of another width, counts as absent.
func fieldUint32(t *hotline.Transaction, fieldType hotline.FieldType) (uint32, bool) {
	field := t.Field(fieldType)
	if field == nil {
		return 0, false
	}
	switch data := field.Data; len(data) {
	case 1:
		return uint32(data[0]), true
	case 2:
		return uint32(binary.BigEndian.Uint16(data)), true
	case 4:
		return binary.BigEndian.Uint32(data), true
	case 8:
		value := binary.BigEndian.Uint64(data)
		if value > math.MaxUint32 {
			return 0, false
		}
		return uint32(value), true
	}
	return 0, false
}
