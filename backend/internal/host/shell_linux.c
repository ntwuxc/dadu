//go:build linux

#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>

#include "_cgo_export.h"

// Same Promise-returning bindings the WebView2 shell exposes via Bind():
// window.webkit.messageHandlers.<name>.postMessage() resolves with the value
// passed to webkit_script_message_reply_return_value().
static const char *dadu_bindings_js =
	"if (!window.__daduQuit) {"
	"  window.__daduQuit = function() {"
	"    return window.webkit.messageHandlers.__daduQuit.postMessage(null);"
	"  };"
	"  window.__daduPickOpen = function() {"
	"    return window.webkit.messageHandlers.__daduPickOpen.postMessage(null);"
	"  };"
	"  window.__daduPickSave = function(suggested) {"
	"    return window.webkit.messageHandlers.__daduPickSave.postMessage(suggested || '');"
	"  };"
	"  window.__daduWin = function(action) {"
	"    return window.webkit.messageHandlers.__daduWin.postMessage(action || '');"
	"  };"
	"}";

void dadu_reply_string(WebKitScriptMessageReply *reply, JSCValue *value,
                       const char *text) {
	JSCContext *ctx = jsc_value_get_context(value);
	JSCValue *out = jsc_value_new_string(ctx, text);
	webkit_script_message_reply_return_value(reply, out);
	g_object_unref(out);
}

// Runs a modal file dialog on the GTK main thread. The nested main loop keeps
// the web view alive while the dialog is open. Returns NULL on cancel.
char *dadu_pick_file(GtkWindow *parent, int save, const char *suggested) {
	GtkWidget *dialog = gtk_file_chooser_dialog_new(
		save ? "保存课程" : "打开课程", parent,
		save ? GTK_FILE_CHOOSER_ACTION_SAVE : GTK_FILE_CHOOSER_ACTION_OPEN,
		"取消", GTK_RESPONSE_CANCEL,
		save ? "保存" : "打开", GTK_RESPONSE_ACCEPT,
		NULL);
	GtkFileChooser *chooser = GTK_FILE_CHOOSER(dialog);
	if (save) {
		gtk_file_chooser_set_current_name(chooser, suggested);
		gtk_file_chooser_set_do_overwrite_confirmation(chooser, TRUE);
	}
	GtkFileFilter *dadu = gtk_file_filter_new();
	gtk_file_filter_set_name(dadu, "dadu 课程文件 (*.dadu)");
	gtk_file_filter_add_pattern(dadu, "*.dadu");
	gtk_file_chooser_add_filter(chooser, dadu);
	GtkFileFilter *all = gtk_file_filter_new();
	gtk_file_filter_set_name(all, "所有文件 (*.*)");
	gtk_file_filter_add_pattern(all, "*");
	gtk_file_chooser_add_filter(chooser, all);

	char *path = NULL;
	if (gtk_dialog_run(GTK_DIALOG(dialog)) == GTK_RESPONSE_ACCEPT) {
		path = gtk_file_chooser_get_filename(chooser);
	}
	gtk_widget_destroy(dialog);
	return path;
}

void dadu_window_minimize(GtkWindow *window) {
	gtk_window_iconify(window);
}

static gboolean dadu_is_fullscreen = FALSE;

// Fullscreen is the only borderless state, so the toggle restores the window
// size GTK saved before gtk_window_fullscreen() was called.
void dadu_window_toggle(GtkWindow *window) {
	if (dadu_is_fullscreen) {
		gtk_window_unfullscreen(window);
		dadu_is_fullscreen = FALSE;
	} else {
		gtk_window_fullscreen(window);
		dadu_is_fullscreen = TRUE;
	}
}

void dadu_window_close(GtkWidget *window) {
	gtk_widget_destroy(window);
}

void dadu_show_error(const char *title, const char *message) {
	int argc = 1;
	char *argv_init[] = { (char *)"dadu", NULL };
	char **argv = argv_init;
	if (!gtk_init_check(&argc, &argv)) {
		return;
	}
	GtkWidget *dialog = gtk_message_dialog_new(
		NULL, GTK_DIALOG_MODAL, GTK_MESSAGE_ERROR, GTK_BUTTONS_OK,
		"%s", title);
	gtk_message_dialog_format_secondary_text(GTK_MESSAGE_DIALOG(dialog), "%s", message);
	gtk_window_set_position(GTK_WINDOW(dialog), GTK_WIN_POS_CENTER);
	gtk_dialog_run(GTK_DIALOG(dialog));
	gtk_widget_destroy(dialog);
}

int dadu_run_shell(const char *title, const char *url, int width, int height,
                   int fullscreen, int maximized, int teacher) {
	int argc = 1;
	char *argv_init[] = { (char *)"dadu", NULL };
	char **argv = argv_init;
	if (!gtk_init_check(&argc, &argv)) {
		return 2;
	}

	GtkWidget *window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_title(GTK_WINDOW(window), title);
	gtk_window_set_default_size(GTK_WINDOW(window), width, height);
	gtk_window_set_position(GTK_WINDOW(window), GTK_WIN_POS_CENTER);
	g_signal_connect(window, "destroy", G_CALLBACK(gtk_main_quit), NULL);
	if (!teacher && !fullscreen) {
		GtkHeaderBar *header = GTK_HEADER_BAR(gtk_header_bar_new());
		gtk_header_bar_set_title(header, title);
		gtk_header_bar_set_show_close_button(header, TRUE);
		gtk_header_bar_set_decoration_layout(header, ":minimize,maximize,close");
		gtk_window_set_titlebar(GTK_WINDOW(window), GTK_WIDGET(header));
	}

	WebKitUserContentManager *ucm = webkit_user_content_manager_new();
	if (teacher) {
		WebKitUserScript *script = webkit_user_script_new(
			dadu_bindings_js, WEBKIT_USER_CONTENT_INJECT_ALL_FRAMES,
			WEBKIT_USER_SCRIPT_INJECT_AT_DOCUMENT_START, NULL, NULL);
		webkit_user_content_manager_add_script(ucm, script);
		webkit_user_script_unref(script);

		webkit_user_content_manager_register_script_message_handler_with_reply(
			ucm, "__daduQuit", NULL);
		g_signal_connect(ucm, "script-message-with-reply-received::__daduQuit",
		                 G_CALLBACK(daduOnQuit), window);
		webkit_user_content_manager_register_script_message_handler_with_reply(
			ucm, "__daduPickOpen", NULL);
		g_signal_connect(ucm, "script-message-with-reply-received::__daduPickOpen",
		                 G_CALLBACK(daduOnPickOpen), window);
		webkit_user_content_manager_register_script_message_handler_with_reply(
			ucm, "__daduPickSave", NULL);
		g_signal_connect(ucm, "script-message-with-reply-received::__daduPickSave",
		                 G_CALLBACK(daduOnPickSave), window);
		webkit_user_content_manager_register_script_message_handler_with_reply(
			ucm, "__daduWin", NULL);
		g_signal_connect(ucm, "script-message-with-reply-received::__daduWin",
		                 G_CALLBACK(daduOnWin), window);
	}

	WebKitSettings *settings = webkit_settings_new_with_settings(
		"enable-developer-extras", FALSE,
		"enable-write-console-messages-to-stdout", FALSE,
		NULL);
	GtkWidget *webview = webkit_web_view_new_with_user_content_manager(ucm);
	webkit_web_view_set_settings(WEBKIT_WEB_VIEW(webview), settings);
	g_object_unref(settings);
	g_object_unref(ucm);
	gtk_container_add(GTK_CONTAINER(window), webview);
	webkit_web_view_load_uri(WEBKIT_WEB_VIEW(webview), url);

	if (fullscreen) {
		gtk_window_fullscreen(GTK_WINDOW(window));
		dadu_is_fullscreen = TRUE;
	} else if (maximized) {
		gtk_window_maximize(GTK_WINDOW(window));
	}
	gtk_widget_show_all(window);
	gtk_main();
	return 0;
}
