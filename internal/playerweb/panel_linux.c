// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI WebKit host
// ## Date Created: 2026-12-12
// ## Description: Place a sandboxed streaming player below the existing application toolbar.

//go:build musicgui && linux && cgo

#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include "_cgo_export.h"

// All GTK objects live on the GTK thread. The trusted Wails view remains
// the toolbar. No script handlers, local asset scheme or user scripts are
// shared with the service view, even during sign-in.
static GtkWidget *toolbar;
static WebKitWebView *guest;
static char *profile;

static void report(WebKitWebView *view, char *event) {
    music_panel_event(event, (char *)webkit_web_view_get_uri(view));
}

static void location_changed(WebKitWebView *view, GParamSpec *param, gpointer data) {
    report(view, "location");
}

static void load_changed(WebKitWebView *view, WebKitLoadEvent event, gpointer data) {
    if (event == WEBKIT_LOAD_STARTED)
        report(view, "loading");
    if (event == WEBKIT_LOAD_FINISHED)
        report(view, "loaded");
}

static gboolean load_failed(WebKitWebView *view, WebKitLoadEvent event, gchar *uri, GError *error,
                            gpointer data) {
    if (!g_error_matches(error, WEBKIT_NETWORK_ERROR, WEBKIT_NETWORK_ERROR_CANCELLED))
        report(view, "error");
    return FALSE;
}

static void terminated(WebKitWebView *view, WebKitWebProcessTerminationReason reason,
                       gpointer data) {
    report(view, "error");
}

static gboolean policy(WebKitWebView *view, WebKitPolicyDecision *decision,
                       WebKitPolicyDecisionType type, gpointer data) {
    if (type != WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION &&
        type != WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION)
        return FALSE;
    WebKitNavigationAction *action = webkit_navigation_policy_decision_get_navigation_action(
        WEBKIT_NAVIGATION_POLICY_DECISION(decision));
    const char *uri = webkit_uri_request_get_uri(webkit_navigation_action_get_request(action));
    gboolean secure = g_str_has_prefix(uri, "https://");
    if (type == WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION) {
        webkit_policy_decision_ignore(decision);
        if (secure && webkit_navigation_action_is_user_gesture(action))
            webkit_web_view_load_uri(view, uri);
        return TRUE;
    }
    if (secure || !g_strcmp0(uri, "about:blank") || g_str_has_prefix(uri, "blob:https://"))
        return FALSE;
    webkit_policy_decision_ignore(decision);
    return TRUE;
}

static gboolean key_press(GtkWidget *widget, GdkEventKey *event, gpointer data) {
    if (event->state & GDK_CONTROL_MASK) {
        if (event->keyval == GDK_KEY_w || event->keyval == GDK_KEY_q) {
            report(guest, event->keyval == GDK_KEY_q ? "quit" : "close");
            return TRUE;
        }
    }
    return FALSE;
}

static gboolean deny_file(GtkWidget *widget, WebKitFileChooserRequest *request, gpointer data) {
    webkit_file_chooser_request_cancel(request);
    return TRUE;
}

static void discard(WebKitWebContext *context, WebKitDownload *download, gpointer data) {
    webkit_download_cancel(download);
}

static void close_panel(void) {
    if (!guest)
        return;
    GtkBox *container = GTK_BOX(gtk_widget_get_parent(toolbar));
    gtk_widget_destroy(GTK_WIDGET(guest));
    guest = NULL;
    g_clear_pointer(&profile, g_free);
    gtk_widget_set_size_request(toolbar, -1, -1);
    gtk_widget_set_vexpand_set(toolbar, FALSE);
    gtk_box_set_child_packing(container, toolbar, TRUE, TRUE, 0, GTK_PACK_START);
    // Keyboard shortcuts should work right away after closing with Ctrl+W.
    GList *children = gtk_container_get_children(GTK_CONTAINER(toolbar));
    if (children && WEBKIT_IS_WEB_VIEW(children->data))
        gtk_widget_grab_focus(children->data);
    g_list_free(children);
    toolbar = NULL;
}

static GtkWidget *app_view(void) {
    GList *windows = gtk_window_list_toplevels();
    GtkWidget *box = NULL;
    for (GList *w = windows; w; w = w->next) {
        if (!GTK_IS_WINDOW(w->data) || g_strcmp0(gtk_window_get_title(w->data), "musicGUI"))
            continue;
        GtkWidget *root = gtk_bin_get_child(GTK_BIN(w->data));
        if (!GTK_IS_BOX(root))
            continue;
        GList *children = gtk_container_get_children(GTK_CONTAINER(root));
        for (GList *c = children; c; c = c->next) {
            if (!GTK_IS_BOX(c->data))
                continue;
            GList *inner = gtk_container_get_children(GTK_CONTAINER(c->data));
            if (inner && WEBKIT_IS_WEB_VIEW(inner->data))
                box = c->data;
            g_list_free(inner);
        }
        g_list_free(children);
        if (box)
            break;
    }
    g_list_free(windows);
    return box;
}

static void open_panel(const char *path, const char *dest) {
    if (guest && g_strcmp0(profile, path))
        close_panel();
    if (guest) {
        webkit_web_view_load_uri(guest, dest);
        return;
    }
    toolbar = app_view();
    if (!toolbar) {
        music_panel_event("unavailable", NULL);
        return;
    }
    profile = g_strdup(path);
    g_autofree char *cache = g_build_filename(path, "cache", NULL);
    g_autofree char *cookies = g_build_filename(path, "cookies.sqlite", NULL);
    WebKitWebsiteDataManager *store = webkit_website_data_manager_new(
        "base-data-directory", path, "base-cache-directory", cache, NULL);
    webkit_website_data_manager_set_persistent_credential_storage_enabled(store, FALSE);
    WebKitWebContext *context = webkit_web_context_new_with_website_data_manager(store);
    webkit_web_context_set_sandbox_enabled(context, TRUE);
    webkit_cookie_manager_set_persistent_storage(webkit_web_context_get_cookie_manager(context),
                                                 cookies, WEBKIT_COOKIE_PERSISTENT_STORAGE_SQLITE);
    g_signal_connect(context, "download-started", G_CALLBACK(discard), NULL);
    guest = WEBKIT_WEB_VIEW(webkit_web_view_new_with_context(context));
    g_object_unref(context);
    g_object_unref(store);
    WebKitSettings *settings = webkit_web_view_get_settings(guest);
    webkit_settings_set_enable_mediasource(settings, TRUE);
    webkit_settings_set_enable_encrypted_media(settings, TRUE);
    webkit_settings_set_enable_fullscreen(settings, FALSE);
    webkit_settings_set_enable_page_cache(settings, FALSE);
    GdkRGBA bg = {0.035, 0.047, 0.074, 1};
    webkit_web_view_set_background_color(guest, &bg);
    g_signal_connect(guest, "notify::uri", G_CALLBACK(location_changed), NULL);
    g_signal_connect(guest, "load-changed", G_CALLBACK(load_changed), NULL);
    g_signal_connect(guest, "load-failed", G_CALLBACK(load_failed), NULL);
    g_signal_connect(guest, "web-process-terminated", G_CALLBACK(terminated), NULL);
    g_signal_connect(guest, "decide-policy", G_CALLBACK(policy), NULL);
    g_signal_connect(guest, "key-press-event", G_CALLBACK(key_press), NULL);
    g_signal_connect(guest, "run-file-chooser", G_CALLBACK(deny_file), NULL);
    GtkBox *container = GTK_BOX(gtk_widget_get_parent(toolbar));
    gtk_box_set_child_packing(container, toolbar, FALSE, FALSE, 0, GTK_PACK_START);
    gtk_widget_set_vexpand(toolbar, FALSE);
    gtk_widget_set_size_request(toolbar, -1, 60);
    gtk_box_pack_start(container, GTK_WIDGET(guest), TRUE, TRUE, 0);
    gtk_widget_show(GTK_WIDGET(guest));
    gtk_widget_grab_focus(GTK_WIDGET(guest));
    webkit_web_view_load_uri(guest, dest);
}

typedef struct {
    char *op, *dest, *path;
} Request;

static gboolean dispatch(gpointer data) {
    Request *r = data;
    if (!g_strcmp0(r->op, "close"))
        close_panel();
    else if (*r->dest)
        open_panel(r->path, r->dest);
    else if (guest && !g_strcmp0(r->op, "back"))
        webkit_web_view_go_back(guest);
    else if (guest && !g_strcmp0(r->op, "forward"))
        webkit_web_view_go_forward(guest);
    else if (guest && !g_strcmp0(r->op, "reload"))
        webkit_web_view_reload(guest);
    g_free(r->op);
    g_free(r->dest);
    g_free(r->path);
    g_free(r);
    return G_SOURCE_REMOVE;
}

void music_panel(const char *op, const char *dest, const char *path) {
    Request *r = g_new(Request, 1);
    *r = (Request){g_strdup(op), g_strdup(dest), g_strdup(path)};
    g_idle_add(dispatch, r);
}
