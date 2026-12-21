package internal

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jhalter/mobius/hotline"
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
	if t.ErrorCode != [4]byte{0, 0, 0, 0} {
		errorText := hotlineText(t.GetField(hotline.FieldError).Data)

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

func (m *Model) HandleKeepAlive(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	return res, err
}

func (m *Model) HandleTranServerMsg(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	now := time.Now().Format(time.RFC850)

	msg := strings.ReplaceAll(hotlineText(t.GetField(hotline.FieldData).Data), "\r", "\n")
	from := hotlineText(t.GetField(hotline.FieldUserName).Data)
	userIDField := t.GetField(hotline.FieldUserID)
	var userID [2]byte
	if len(userIDField.Data) >= 2 {
		copy(userID[:], userIDField.Data[:2])
	}

	// Send message to Bubble Tea program to update the originating session.
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       serverMsgMsg{from: from, userID: userID, text: msg, time: now},
	})

	return res, err
}

func (m *Model) HandleGetFileNameList(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	var files []hotline.FileNameWithInfo
	for _, f := range t.Fields {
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
		if _, parseErr := fn.Write(f.Data); parseErr != nil {
			continue
		}
		files = append(files, fn)
	}

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       filesMsg{txID: t.ID, files: files},
	})

	return res, err
}

func (m *Model) TranGetMsgs(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	messageBoardText := hotlineText(t.GetField(hotline.FieldData).Data)
	messageBoardText = strings.ReplaceAll(messageBoardText, "\r", "\n")

	// Send message to Bubble Tea program to update UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       messageBoardMsg{text: messageBoardText},
	})

	return res, err
}

func (m *Model) HandleNotifyChangeUser(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: userChangedMsg{user: parseNotifiedUser(t)}})
	return res, err
}

// parseNotifiedUser reads the user a change notification describes, from its
// user ID, name, icon and flags fields.
func parseNotifiedUser(t *hotline.Transaction) hotline.User {
	var user hotline.User
	if userIDField := t.GetField(hotline.FieldUserID); userIDField != nil {
		copy(user.ID[:], userIDField.Data)
	}
	if nameField := t.GetField(hotline.FieldUserName); nameField != nil {
		user.Name = hotlineText(nameField.Data)
	}
	if iconField := t.GetField(hotline.FieldUserIconID); iconField != nil {
		user.Icon = append([]byte(nil), iconField.Data...)
	}
	if flagsField := t.GetField(hotline.FieldUserFlags); flagsField != nil {
		user.Flags = append([]byte(nil), flagsField.Data...)
	}
	return user
}

func (m *Model) HandleNotifyDeleteUser(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	sessionID := getSessionIDFromContext(ctx)
	userIDField := t.GetField(hotline.FieldUserID)
	var userID [2]byte
	if userIDField != nil {
		copy(userID[:], userIDField.Data)
	}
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
			name: singleLineText(printableText(t.GetField(hotline.FieldUserName).Data)),
			text: printableText(t.GetField(hotline.FieldData).Data),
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
		if _, err := user.Write(field.Data); err != nil {
			return nil, fmt.Errorf("unable to read user data: %w", err)
		}
		user.Icon = append([]byte(nil), user.Icon...)
		user.Flags = append([]byte(nil), user.Flags...)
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
	chatText := hotlineText(t.GetField(hotline.FieldData).Data)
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
	accessField := t.GetField(hotline.FieldUserAccess)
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

	// A 1.5+ server sends this flag in place of an agreement for accounts
	// that need none; the client still has to send TranAgreed.
	if noAgreement := t.GetField(hotline.FieldNoServerAgreement).Data; len(noAgreement) > 0 && noAgreement[0] == 1 {
		m.send(SessionMsg{
			SessionID: getSessionIDFromContext(ctx),
			Msg:       agreementMsg{none: true},
		})
		return res, err
	}

	agreement := hotlineText(t.GetField(hotline.FieldData).Data)
	agreement = strings.ReplaceAll(agreement, "\r", "\n")

	// Show the agreement for the session that received it, even if the user
	// switches tabs before the update loop handles this message.
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       agreementMsg{text: agreement},
	})

	return res, err
}

func (m *Model) HandleClientTranLogin(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, errors.New("login error")
	}

	// Send a scoped message; the update loop owns session initialization.
	m.send(serverConnectedMsg{
		sessionID:     getSessionIDFromContext(ctx),
		legacyLogin:   usesLegacyLogin(t),
		serverVersion: loginServerVersion(t),
	})

	if err := c.Send(hotline.NewTransaction(hotline.TranGetUserNameList, [2]byte{})); err != nil {
		m.logger.Error("err", "err", err)
	}
	// The banner is optional decoration; servers without one reply with an
	// error that HandleDownloadBanner ignores.
	if err := c.Send(hotline.NewTransaction(hotline.TranDownloadBanner, [2]byte{})); err != nil {
		m.logger.Debug("Banner request failed", "err", err)
	}

	return res, err
}

// usesLegacyLogin reports whether a login reply comes from a server that
// uses the 1.2.3 login flow. Servers for 1.5 and later clients put their
// version in the reply and wait for TranAgreed before they let the user in;
// older servers reply without one and reject TranAgreed as unknown.
func usesLegacyLogin(t *hotline.Transaction) bool {
	version := t.GetField(hotline.FieldVersion).Data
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
	if t.ErrorCode == [4]byte{0, 0, 0, 0} {
		return false
	}
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       transferRejectedMsg{txID: t.ID, text: hotlineText(t.GetField(hotline.FieldError).Data)},
	})
	return true
}

func (m *Model) HandleDownloadFolder(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if m.checkTransferTransactionError(ctx, t) {
		return nil, nil
	}

	refNumField := t.GetField(hotline.FieldRefNum)
	transferSize, hasTransferSize := fieldUint32(t, hotline.FieldTransferSize)
	itemCount, hasItemCount := fieldUint32(t, hotline.FieldFolderItemCount)

	if refNumField == nil || len(refNumField.Data) < 4 || !hasTransferSize || !hasItemCount || itemCount > math.MaxUint16 {
		return nil, fmt.Errorf("missing required fields in folder download response")
	}

	var refNumBytes [4]byte
	copy(refNumBytes[:], refNumField.Data)

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg: folderDownloadReplyMsg{
			txID:         t.ID,
			refNum:       refNumBytes,
			transferSize: transferSize,
			itemCount:    uint16(itemCount),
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
	return m.HandleUploadFile(ctx, c, t)
}

func (m *Model) HandleDownloadFile(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if m.checkTransferTransactionError(ctx, t) {
		return nil, nil
	}

	refNumField := t.GetField(hotline.FieldRefNum)
	transferSize, hasTransferSize := fieldUint32(t, hotline.FieldTransferSize)
	if refNumField == nil || len(refNumField.Data) < 4 || !hasTransferSize {
		return nil, fmt.Errorf("missing required fields in download response")
	}

	// Servers before 1.5, such as 1.2.3, send no file size; the transfer
	// size stands in for it, as in other clients.
	fileSize, hasFileSize := fieldUint32(t, hotline.FieldFileSize)
	if !hasFileSize {
		fileSize = transferSize
	}

	var refNumBytes [4]byte
	copy(refNumBytes[:], refNumField.Data)

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg: downloadReplyMsg{
			txID:         t.ID,
			refNum:       refNumBytes,
			transferSize: transferSize,
			fileSize:     fileSize,
		},
	})

	return nil, nil
}

func (m *Model) HandleUploadFile(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	refNumField := t.GetField(hotline.FieldRefNum)
	if refNumField == nil || len(refNumField.Data) < 4 {
		return nil, fmt.Errorf("missing reference number in upload response")
	}

	var refNumBytes [4]byte
	copy(refNumBytes[:], refNumField.Data)

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg: uploadReplyMsg{
			txID:   t.ID,
			refNum: refNumBytes,
		},
	})
	m.logger.Info("Upload transaction ID", "id", uint32Value(t.ID))

	return nil, nil
}

func (m *Model) HandleGetFileInfo(ctx context.Context, c *hotline.Client, t *hotline.Transaction) ([]hotline.Transaction, error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	// Extract file info fields from response
	msg := fileInfoMsg{
		fileName: hotlineText(t.GetField(hotline.FieldFileName).Data),
	}

	// Extract type and creator strings with nil checks
	if typeField := t.GetField(hotline.FieldFileTypeString); typeField != nil {
		msg.fileTypeString = hotlineText(typeField.Data)
	}
	if creatorField := t.GetField(hotline.FieldFileCreatorString); creatorField != nil {
		msg.fileCreatorString = hotlineText(creatorField.Data)
	}

	// Extract fixed-size fields
	fileTypeData := t.GetField(hotline.FieldFileType).Data
	if len(fileTypeData) >= 4 {
		copy(msg.fileType[:], fileTypeData[:4])
	}

	createDateField := t.GetField(hotline.FieldFileCreateDate)
	if createDateField != nil && len(createDateField.Data) >= 8 {
		copy(msg.createDate[:], createDateField.Data[:8])
	}

	modifyDateField := t.GetField(hotline.FieldFileModifyDate)
	if modifyDateField != nil && len(modifyDateField.Data) >= 8 {
		copy(msg.modifyDate[:], modifyDateField.Data[:8])
	}

	// Extract optional fields
	commentField := t.GetField(hotline.FieldFileComment)
	if commentField != nil && len(commentField.Data) > 0 {
		msg.comment = hotlineText(commentField.Data)
	}

	msg.fileSize, msg.hasFileSize = fieldUint32(t, hotline.FieldFileSize)

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       msg,
	})
	return nil, nil
}

func (m *Model) HandleGetNewsCatNameList(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	var categories []newsItem

	// Parse category list data from transaction fields
	for _, f := range t.Fields {
		m.logger.Debug("News category list field", "fieldType", binary.BigEndian.Uint16(f.Type[:]), "catlist", f.Type == hotline.FieldNewsCatListData15)
		if f.Type == hotline.FieldNewsCatListData15 {
			if validateErr := validateNewsCategoryListData15(f.Data); validateErr != nil {
				m.logger.Error("Error parsing category data", "err", validateErr)
				continue
			}

			var catData hotline.NewsCategoryListData15
			_, err = catData.Write(f.Data)
			if err != nil {
				m.logger.Error("Error parsing category data", "err", err)
				continue
			}

			// Determine if this is a bundle or category
			isBundle := bytes.Equal(catData.Type[:], hotline.NewsBundle[:])

			categories = append(categories, newsItem{
				name:     hotlineText([]byte(catData.Name)),
				isBundle: isBundle,
			})
		}
	}

	// Send categories to UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       newsCategoriesMsg{categories: categories},
	})

	return res, err
}

func validateNewsCategoryListData15(data []byte) error {
	// Type(2), count(2), and name length(1).
	const baseHeaderSize = 5
	if len(data) < baseHeaderSize {
		return fmt.Errorf("category list record is %d bytes, want at least %d", len(data), baseHeaderSize)
	}

	nameLengthOffset := 4
	if bytes.Equal(data[:2], hotline.NewsCategory[:]) {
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
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	var articles []newsArticleItem

	// Get the NewsArtListData field
	artListField := t.GetField(hotline.FieldNewsArtListData)
	if err := validateNewsArtListHeader(artListField.Data); err != nil {
		return res, err
	}

	// Parse the NewsArtListData using the Write method
	var artListData hotline.NewsArtListData
	_, err = artListData.Write(artListField.Data)
	if err != nil {
		m.logger.Error("Error parsing article list data", "err", err)
		return res, err
	}

	// Parse individual articles from the NewsArtList payload
	data := artListData.NewsArtList
	offset := 0
	for i := 0; i < artListData.Count && offset < len(data); i++ {
		if offset+4 > len(data) {
			break
		}

		// Read article ID (4 bytes)
		articleID := binary.BigEndian.Uint32(data[offset : offset+4])
		offset += 4

		// Read timestamp (8 bytes), parent ID (4 bytes), then skip flags (4 bytes) and flavor count (2 bytes)
		if offset+18 > len(data) {
			break
		}
		timestamp := [8]byte{}
		copy(timestamp[:], data[offset:offset+8])
		offset += 8

		// Read parent ID (4 bytes)
		parentID := binary.BigEndian.Uint32(data[offset : offset+4])
		offset += 4

		offset += 4 + 2 // skip flags + flavor count

		// Read title (1 byte length + data)
		if offset+1 > len(data) {
			break
		}
		titleLen := int(data[offset])
		offset++
		if offset+titleLen > len(data) {
			break
		}
		title := hotlineText(data[offset : offset+titleLen])
		offset += titleLen

		// Read poster (1 byte length + data)
		if offset+1 > len(data) {
			break
		}
		posterLen := int(data[offset])
		offset++
		if offset+posterLen > len(data) {
			break
		}
		poster := hotlineText(data[offset : offset+posterLen])
		offset += posterLen

		// Skip flavor text (1 byte length + data) and article size (2 bytes)
		if offset+1 > len(data) {
			break
		}
		flavorLen := int(data[offset])
		offset++
		if offset+flavorLen+2 > len(data) {
			break
		}
		offset += flavorLen + 2 // skip flavor + article size

		articles = append(articles, newsArticleItem{
			id:          articleID,
			title:       title,
			poster:      poster,
			date:        timestamp,
			parentID:    parentID,
			depth:       0,
			isExpanded:  false,
			hasChildren: false,
		})
	}

	// Send articles to UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       newsArticlesMsg{articles: articles},
	})

	return res, err
}

func validateNewsArtListHeader(data []byte) error {
	// ID(4), article count(4), name length(1), and description length(1).
	if len(data) < 10 {
		return fmt.Errorf("article list header is %d bytes, want at least 10", len(data))
	}

	offset := 8
	nameSize := int(data[offset])
	offset++
	if nameSize > len(data)-offset {
		return fmt.Errorf("article list name length %d exceeds remaining payload %d", nameSize, len(data)-offset)
	}
	offset += nameSize
	if offset >= len(data) {
		return fmt.Errorf("article list is missing its description length")
	}

	descriptionSize := int(data[offset])
	offset++
	if descriptionSize > len(data)-offset {
		return fmt.Errorf("article list description length %d exceeds remaining payload %d", descriptionSize, len(data)-offset)
	}
	return nil
}

func (m *Model) HandleGetNewsArtData(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	// Parse article data from transaction fields
	var article hotline.NewsArtData
	article.Title = hotlineText(t.GetField(hotline.FieldNewsArtTitle).Data)
	article.Poster = hotlineText(t.GetField(hotline.FieldNewsArtPoster).Data)
	article.Data = hotlineText(t.GetField(hotline.FieldNewsArtData).Data)
	article.Data = strings.ReplaceAll(article.Data, "\r", "\n")

	dateField := t.GetField(hotline.FieldNewsArtDate)
	if len(dateField.Data) >= 8 {
		copy(article.Date[:], dateField.Data[:8])
	}

	// Send article to UI
	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       newsArticleDataMsg{article: article},
	})

	return res, err
}

func (m *Model) HandlePostNewsArt(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		m.logger.Error("Error posting news article")
		return nil, nil
	}

	m.logger.Info("News article posted successfully")
	return res, err
}

func (m *Model) HandleNewNewsFldr(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		m.logger.Error("Error creating news bundle")
		return nil, nil
	}

	m.logger.Info("News bundle created successfully")
	return res, err
}

func (m *Model) HandleNewNewsCat(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		m.logger.Error("Error creating news category")
		return nil, nil
	}

	m.logger.Info("News category created successfully")
	return res, err
}

func (m *Model) HandleNewMsg(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	m.send(SessionMsg{SessionID: getSessionIDFromContext(ctx), Msg: newNewsMsg{}})
	return res, err
}

func (m *Model) HandleTranAgreed(ctx context.Context, c *hotline.Client, t *hotline.Transaction) (res []hotline.Transaction, err error) {
	if m.checkTransactionError(ctx, t) {
		return nil, nil
	}

	m.send(SessionMsg{
		SessionID: getSessionIDFromContext(ctx),
		Msg:       agreedMsg{},
	})
	if err := c.Send(hotline.NewTransaction(hotline.TranGetUserNameList, [2]byte{})); err != nil {
		m.logger.Error("err", "err", err)
	}

	return res, err
}

// fieldUint32 reads an integer field of t. Hotline integers are as wide as
// their value needs: official servers send 2 bytes when the value fits, so a
// 1.2.3 server's transfer size for a small file is 2 bytes, not 4. A value
// that does not fit in 32 bits, or a field of another width, counts as absent.
func fieldUint32(t *hotline.Transaction, fieldType hotline.FieldType) (uint32, bool) {
	field := t.GetField(fieldType)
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
