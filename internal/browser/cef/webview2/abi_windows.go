// Package webview2 describes the Windows SDK COM slots used by Edzet. The
// loader handles environment discovery. These are native, pointer-sized ABI
// declarations, so no Go strings or Go bool pointers cross a COM boundary.
package webview2

import "syscall"

type ComProc uintptr

//go:uintptrescapes
func (p ComProc) Call(args ...uintptr) (uintptr, uintptr, error) {
	return syscall.SyscallN(uintptr(p), args...)
}

type Object[T any] struct{ Vtbl *T }
type Unknown struct{ QueryInterface, AddRef, Release ComProc }
type ICoreWebView2 = Object[View]
type View struct {
	Unknown
	GetSettings, GetSource, Navigate, NavigateToString                                                                   ComProc
	AddNavigationStarting, RemoveNavigationStarting, AddContentLoading, RemoveContentLoading                             ComProc
	AddSourceChanged, RemoveSourceChanged, AddHistoryChanged, RemoveHistoryChanged                                       ComProc
	AddNavigationCompleted, RemoveNavigationCompleted, AddFrameNavigationStarting, RemoveFrameNavigationStarting         ComProc
	AddFrameNavigationCompleted, RemoveFrameNavigationCompleted, AddScriptDialogOpening, RemoveScriptDialogOpening       ComProc
	AddPermissionRequested, RemovePermissionRequested, AddProcessFailed, RemoveProcessFailed                             ComProc
	AddScriptToExecuteOnDocumentCreated, RemoveScriptToExecuteOnDocumentCreated, ExecuteScript, CapturePreview           ComProc
	Reload, PostWebMessageAsJson, PostWebMessageAsString, AddWebMessageReceived, RemoveWebMessageReceived                ComProc
	CallDevToolsProtocolMethod, GetBrowserProcessID, GetCanGoBack, GetCanGoForward, GoBack, GoForward                    ComProc
	GetDevToolsProtocolEventReceiver, Stop, AddNewWindowRequested, RemoveNewWindowRequested                              ComProc
	AddDocumentTitleChanged, RemoveDocumentTitleChanged, GetDocumentTitle                                                ComProc
	AddHostObjectToScript, RemoveHostObjectFromScript, OpenDevToolsWindow                                                ComProc
	AddContainsFullScreenElementChanged, RemoveContainsFullScreenElementChanged, GetContainsFullScreenElement            ComProc
	AddWebResourceRequested, RemoveWebResourceRequested, AddWebResourceRequestedFilter, RemoveWebResourceRequestedFilter ComProc
	AddWindowCloseRequested, RemoveWindowCloseRequested                                                                  ComProc
}

// ICoreWebView2_22 inherits all earlier interfaces, including unused slots.
type View22 struct {
	View
	_                                                      [14]ComProc
	AddDownloadStarting                                    ComProc
	_                                                      [8]ComProc
	PutIsMuted                                             ComProc
	_                                                      [20]ComProc
	GetProfile                                             ComProc
	_                                                      [3]ComProc
	AddFaviconChanged, RemoveFaviconChanged, GetFaviconURI ComProc
	_                                                      [5]ComProc
	AddLaunchingExternalURIScheme                          ComProc
	_                                                      [5]ComProc
	AddWebResourceRequestedFilterWithRequestSourceKinds    ComProc
}

type Environment struct {
	Unknown
	CreateController, CreateWebResourceResponse ComProc
}
type Controller struct {
	Unknown
	GetIsVisible, PutIsVisible, GetBounds, PutBounds, GetZoomFactor, PutZoomFactor ComProc
	_                                                                              [14]ComProc
	NotifyParentWindowPositionChanged, Close, GetCoreWebView2                      ComProc
}
type Settings struct {
	Unknown
	GetIsScriptEnabled, PutIsScriptEnabled, GetIsWebMessageEnabled, PutIsWebMessageEnabled                                 ComProc
	GetAreDefaultScriptDialogsEnabled, PutAreDefaultScriptDialogsEnabled                                                   ComProc
	GetIsStatusBarEnabled, PutIsStatusBarEnabled, GetAreDevToolsEnabled, PutAreDevToolsEnabled                             ComProc
	GetAreDefaultContextMenusEnabled, PutAreDefaultContextMenusEnabled, GetAreHostObjectsAllowed, PutAreHostObjectsAllowed ComProc
}
type Navigation struct {
	Unknown
	GetURI, GetIsUserInitiated, GetIsRedirected, GetRequestHeaders, GetCancel, PutCancel ComProc
}
type Completion struct {
	Unknown
	GetIsSuccess, GetWebErrorStatus ComProc
}
type Resource struct {
	Unknown
	GetRequest, GetResponse, PutResponse, GetDeferral, GetResourceContext ComProc
}
type Request struct {
	Unknown
	GetURI ComProc
}
type Popup struct {
	Unknown
	GetURI, PutNewWindow, GetNewWindow, PutHandled, GetHandled, GetIsUserInitiated ComProc
}
type Dialog struct {
	Unknown
	GetURI, GetKind, GetMessage, Accept, GetDefaultText, GetResultText, PutResultText, GetDeferral ComProc
}
type Deferral struct {
	Unknown
	Complete ComProc
}
type Download struct {
	Unknown
	GetDownloadOperation, GetCancel, PutCancel, GetResultFilePath, PutResultFilePath, GetHandled, PutHandled ComProc
}
type Operation struct {
	Unknown
	_                                                                                                                         [4]ComProc
	AddStateChanged, RemoveStateChanged, GetURI, GetContentDisposition, GetMimeType, GetTotalBytesToReceive, GetBytesReceived ComProc
	GetEstimatedEndTime, GetResultFilePath, GetState, GetInterruptReason, Cancel                                              ComProc
}
type Profile2 struct {
	Unknown
	_                    [9]ComProc
	ClearBrowsingDataAll ComProc
}
type ExternalURI struct {
	Unknown
	GetURI, GetInitiatingOrigin, GetIsUserInitiated, GetCancel, PutCancel ComProc
}
type Permission struct {
	Unknown
	GetURI, GetPermissionKind, GetIsUserInitiated, GetState, PutState ComProc
}
