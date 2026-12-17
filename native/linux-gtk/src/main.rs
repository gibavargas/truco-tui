mod i18n;
mod intents;
mod models;
mod truco_core;
mod window;

use std::cell::RefCell;
use std::rc::Rc;

use adw::prelude::*;
use gtk::gdk;
use gtk::glib;
use serde::Deserialize;

use i18n::{text, Locale};
use intents::{
    to_json, AppIntent, CreateHostPayload, GameActionPayload, HostVotePayload, JoinSessionPayload,
    NewOfflineGamePayload, ReplacementInvitePayload, SendChatPayload, SetLocalePayload,
};
use models::{ActionSnapshot, AppEvent, GameSnapshot, SnapshotBundle};
use truco_core::TrucoCore;

#[derive(Clone)]
struct MatchOverlayWidgets {
    logs_box: gtk::Box,
    chat_panel: gtk::Box,
    chat_list: gtk::ListBox,
    quick_replies_box: gtk::Box,
}

struct AppState {
    pub core: Option<TrucoCore>,
    pub window: window::TrucoWindow,
    pub match_widgets: MatchOverlayWidgets,
    pub last_snapshot_str: String,
    pub current_invite_key: Option<String>,
    pub locale: Locale,
    pub last_actions: Option<ActionSnapshot>,
    pub last_pending_raise_to: i32,
}

fn main() {
    let app = adw::Application::builder()
        .application_id("dev.truco.Native")
        .build();

    app.connect_startup(|_| load_css());

    app.connect_activate(|app| {
        let window = window::TrucoWindow::new(app);
        let locale = Locale::PtBr;
        let core = TrucoCore::new();

        let logs_box = gtk::Box::new(gtk::Orientation::Vertical, 4);
        let chat_panel = gtk::Box::new(gtk::Orientation::Vertical, 6);
        let chat_title = gtk::Label::new(Some(text(locale, "match-chat-title")));
        chat_title.add_css_class("section-title");
        chat_title.set_halign(gtk::Align::Start);
        let chat_list = gtk::ListBox::new();
        chat_list.set_selection_mode(gtk::SelectionMode::None);
        let chat_scroll = gtk::ScrolledWindow::builder()
            .child(&chat_list)
            .min_content_height(90)
            .max_content_height(130)
            .min_content_width(220)
            .build();
        let quick_replies_box = gtk::Box::new(gtk::Orientation::Horizontal, 4);
        quick_replies_box.set_halign(gtk::Align::Start);
        let chat_entry_row = gtk::Box::new(gtk::Orientation::Horizontal, 6);
        let match_chat_entry = gtk::Entry::new();
        match_chat_entry.set_hexpand(true);
        match_chat_entry.set_placeholder_text(Some(text(locale, "chat-placeholder")));
        let match_chat_send = gtk::Button::with_label(text(locale, "send"));
        match_chat_send.add_css_class("pill-button");
        chat_entry_row.append(&match_chat_entry);
        chat_entry_row.append(&match_chat_send);
        chat_panel.append(&chat_title);
        chat_panel.append(&chat_scroll);
        chat_panel.append(&quick_replies_box);
        chat_panel.append(&chat_entry_row);
        chat_panel.set_visible(false);

        window.log_box().append(&logs_box);
        window.log_box().append(&chat_panel);

        let match_widgets = MatchOverlayWidgets {
            logs_box,
            chat_panel,
            chat_list,
            quick_replies_box,
        };

        let state = Rc::new(RefCell::new(AppState {
            core: core.clone().ok(),
            window: window.clone(),
            match_widgets,
            last_snapshot_str: String::new(),
            current_invite_key: None,
            locale,
            last_actions: None,
            last_pending_raise_to: 0,
        }));

        {
            let entry_click = match_chat_entry.clone();
            let state_click = state.clone();
            match_chat_send.connect_clicked(move |_| {
                send_chat_from_entry(&state_click, &entry_click);
            });
            let entry_enter = match_chat_entry.clone();
            let state_enter = state.clone();
            match_chat_entry.connect_activate(move |_| {
                send_chat_from_entry(&state_enter, &entry_enter);
            });
        }

        apply_locale(&window, locale);
        connect_shell_actions(&state);
        connect_primary_actions(&state);
        bind_poll_loop(&state);

        match core {
            Ok(core) => {
                set_status(
                    &window,
                    &format!(
                        "{}: {}",
                        text(locale, "table-ready"),
                        core.library_path().display()
                    ),
                );
                hide_banner(&window);
            }
            Err(err) => {
                let message = if err.to_string().contains("not found") {
                    text(locale, "missing-core").to_string()
                } else {
                    format!("{} {}", text(locale, "bad-core"), err)
                };
                show_banner(&window, &message);
                set_status(&window, &message);
                disable_session_actions(&window);
            }
        }

        adw::prelude::GtkWindowExt::present(&window);
    });

    app.run();
}

fn connect_shell_actions(state: &Rc<RefCell<AppState>>) {
    let window = state.borrow().window.clone();
    window.btn_banner_close().connect_clicked(glib::clone!(
        #[weak]
        window,
        move |_| {
            hide_banner(&window);
        }
    ));

    let key_controller = gtk::EventControllerKey::new();
    let key_state = state.clone();
    key_controller.connect_key_pressed(move |_, keyval, _, modifier| {
        if modifier.intersects(
            gdk::ModifierType::CONTROL_MASK
                | gdk::ModifierType::ALT_MASK
                | gdk::ModifierType::SUPER_MASK
                | gdk::ModifierType::META_MASK,
        ) {
            return glib::Propagation::Proceed;
        }
        let (win_clone, core_opt, actions_opt, pending_raise_to, locale) = {
            let state_ref = key_state.borrow();
            if let Some(focused) = gtk::prelude::GtkWindowExt::focus(&state_ref.window) {
                if focused.is::<gtk::Editable>() || focused.is::<gtk::Text>() {
                    return glib::Propagation::Proceed;
                }
            }
            (
                state_ref.window.clone(),
                state_ref.core.clone(),
                state_ref.last_actions.clone(),
                state_ref.last_pending_raise_to,
                state_ref.locale,
            )
        };
        let (Some(core), Some(actions)) = (core_opt.as_ref(), actions_opt.as_ref()) else {
            return glib::Propagation::Proceed;
        };
        let Some(ch) = keyval.to_unicode().map(|c| c.to_ascii_lowercase()) else {
            return glib::Propagation::Proceed;
        };
        let action = resolve_truco_hotkey(ch, actions, pending_raise_to);
        if let Some(act) = action {
            dispatch_game_action(&win_clone, core, locale, act, None);
            return glib::Propagation::Stop;
        }
        glib::Propagation::Proceed
    });
    window.add_controller(key_controller);

    let copy_state = state.clone();
    window.btn_copy_invite().connect_clicked(move |_| {
        let state_ref = copy_state.borrow();
        if let Some(key) = state_ref.current_invite_key.as_deref() {
            if let Some(display) = gdk::Display::default() {
                let clipboard = display.clipboard();
                clipboard.set_text(&key);
                push_toast(&state_ref.window, text(state_ref.locale, "copied"));
            }
        } else {
            push_toast(
                &state_ref.window,
                text(state_ref.locale, "copy-key-missing"),
            );
        }
    });

    let locale_state = state.clone();
    window.dd_locale().connect_selected_notify(move |dd| {
        let mut state_ref = locale_state.borrow_mut();
        state_ref.locale = if dd.selected() == 1 {
            Locale::EnUs
        } else {
            Locale::PtBr
        };
        apply_locale(&state_ref.window, state_ref.locale);
        let intent = AppIntent::with_payload(
            "set_locale",
            SetLocalePayload {
                locale: state_ref.locale.code(),
            },
        );
        dispatch_serialized(&mut state_ref, &intent, None);
    });
}

fn connect_primary_actions(state: &Rc<RefCell<AppState>>) {
    let window = state.borrow().window.clone();

    let offline_state = state.clone();
    window.btn_start_demo().connect_clicked(move |_| {
        let mut state_ref = offline_state.borrow_mut();
        let player_name = fallback_name(
            state_ref.window.entry_player_name().text().as_str(),
            state_ref.locale,
        );
        let num_players = if state_ref.window.dd_num_players().selected() == 1 {
            4
        } else {
            2
        };
        let (player_names, cpu_flags) = if num_players == 4 {
            (
                vec![
                    player_name,
                    text(state_ref.locale, "cpu-right").to_string(),
                    text(state_ref.locale, "cpu-partner").to_string(),
                    text(state_ref.locale, "cpu-left").to_string(),
                ],
                vec![false, true, true, true],
            )
        } else {
            (
                vec![
                    player_name,
                    text(state_ref.locale, "cpu-opponent").to_string(),
                ],
                vec![false, true],
            )
        };
        let locale_intent = AppIntent::with_payload(
            "set_locale",
            SetLocalePayload {
                locale: state_ref.locale.code(),
            },
        );
        dispatch_serialized(&mut state_ref, &locale_intent, None);
        let intent = AppIntent::with_payload(
            "new_offline_game",
            NewOfflineGamePayload {
                player_names,
                cpu_flags,
            },
        );
        let fallback_error = text(state_ref.locale, "connection-error").to_string();
        dispatch_serialized(&mut state_ref, &intent, Some(fallback_error.as_str()));
    });

    let host_state = state.clone();
    window.btn_host_online().connect_clicked(move |_| {
        let mut state_ref = host_state.borrow_mut();
        let host_name = fallback_name(
            state_ref.window.entry_player_name().text().as_str(),
            state_ref.locale,
        );
        let num_players = if state_ref.window.dd_num_players().selected() == 1 {
            4
        } else {
            2
        };
        let relay_url_value = state_ref.window.entry_relay_url().text().to_string();
        let relay_url = if relay_url_value.trim().is_empty() {
            None
        } else {
            Some(relay_url_value.trim())
        };
        let transport_mode =
            selected_transport_mode(state_ref.window.dd_transport_mode().selected());
        let intent = AppIntent::with_payload(
            "create_host_session",
            CreateHostPayload {
                host_name: &host_name,
                num_players,
                relay_url,
                transport_mode: Some(transport_mode),
                coordinator_url: None,
                tailnet_control_url: None,
            },
        );
        let fallback_error = text(state_ref.locale, "connection-error").to_string();
        dispatch_serialized(&mut state_ref, &intent, Some(fallback_error.as_str()));
    });

    let join_state = state.clone();
    window.btn_join_online().connect_clicked(move |_| {
        let mut state_ref = join_state.borrow_mut();
        let name = fallback_name(
            state_ref.window.entry_player_name().text().as_str(),
            state_ref.locale,
        );
        let key = state_ref.window.entry_invite_key().text().to_string();
        if key.trim().is_empty() {
            show_banner(
                &state_ref.window,
                text(state_ref.locale, "join-key-required"),
            );
            return;
        }
        let desired_role = match state_ref.window.dd_desired_role().selected() {
            1 => Some("partner"),
            2 => Some("opponent"),
            _ => None,
        };
        let intent = AppIntent::with_payload(
            "join_session",
            JoinSessionPayload {
                key: key.trim(),
                player_name: &name,
                desired_role,
            },
        );
        let fallback_error = text(state_ref.locale, "connection-error").to_string();
        dispatch_serialized(&mut state_ref, &intent, Some(fallback_error.as_str()));
    });

    let start_online_state = state.clone();
    window.btn_start_online_match().connect_clicked(move |_| {
        let mut state_ref = start_online_state.borrow_mut();
        let intent = AppIntent::without_payload("start_hosted_match");
        let fallback_error = text(state_ref.locale, "connection-error").to_string();
        dispatch_serialized(&mut state_ref, &intent, Some(fallback_error.as_str()));
    });

    let leave_state = state.clone();
    window.btn_leave_online().connect_clicked(move |_| {
        let mut state_ref = leave_state.borrow_mut();
        let intent = AppIntent::without_payload("close_session");
        dispatch_serialized(&mut state_ref, &intent, None);
        clear_listbox(&state_ref.window.list_chat());
        clear_listbox(&state_ref.match_widgets.chat_list);
    });

    let leave_match_state = state.clone();
    window.btn_leave_match().connect_clicked(move |_| {
        let mut state_ref = leave_match_state.borrow_mut();
        let intent = AppIntent::without_payload("close_session");
        dispatch_serialized(&mut state_ref, &intent, None);
        state_ref.window.game_over_overlay().set_visible(false);
        state_ref.window.trick_end_overlay().set_visible(false);
        state_ref
            .window
            .main_stack()
            .set_visible_child_name("lobby");
        clear_listbox(&state_ref.window.list_chat());
        clear_listbox(&state_ref.match_widgets.chat_list);
    });

    let chat_state = state.clone();
    window
        .btn_send_chat()
        .connect_clicked(move |_| send_chat(&chat_state));
    let chat_state_enter = state.clone();
    window
        .entry_chat()
        .connect_activate(move |_| send_chat(&chat_state_enter));

    let join_enter_state = state.clone();
    window.entry_invite_key().connect_activate(move |_| {
        let btn = join_enter_state.borrow().window.btn_join_online();
        btn.emit_clicked();
    });

    let host_enter_state = state.clone();
    window.entry_relay_url().connect_activate(move |_| {
        let btn = host_enter_state.borrow().window.btn_host_online();
        btn.emit_clicked();
    });

    let back_state = state.clone();
    window.btn_back_lobby().connect_clicked(move |_| {
        let mut state_ref = back_state.borrow_mut();
        let intent = AppIntent::without_payload("close_session");
        dispatch_serialized(&mut state_ref, &intent, None);
        state_ref.window.game_over_overlay().set_visible(false);
        state_ref.window.trick_end_overlay().set_visible(false);
        state_ref
            .window
            .main_stack()
            .set_visible_child_name("lobby");
        clear_listbox(&state_ref.window.list_chat());
        clear_listbox(&state_ref.match_widgets.chat_list);
    });
}

fn bind_poll_loop(state: &Rc<RefCell<AppState>>) {
    let state = state.clone();
    glib::timeout_add_local(std::time::Duration::from_millis(50), move || {
        let mut app = state.borrow_mut();
        let Some(core) = app.core.clone() else {
            return glib::ControlFlow::Continue;
        };

        for _ in 0..64 {
            match core.poll_event() {
                Ok(Some(event_str)) => {
                    if let Ok(ev) = serde_json::from_str::<AppEvent>(&event_str) {
                        process_event(&mut app, &ev);
                    }
                }
                Ok(None) => break,
                Err(err) => {
                    show_banner(&app.window, &err.to_string());
                    break;
                }
            }
        }

        match core.snapshot() {
            Ok(Some(snapshot_str)) => {
                if snapshot_str != app.last_snapshot_str {
                    app.last_snapshot_str = snapshot_str.clone();
                    if let Some(bundle) = SnapshotBundle::from_json(&snapshot_str) {
                        if let Some(locale_code) = bundle.locale.as_deref() {
                            app.locale = Locale::from_code(locale_code);
                            apply_locale(&app.window, app.locale);
                        }
                        app.current_invite_key = bundle
                            .lobby
                            .as_ref()
                            .and_then(|lobby| lobby.invite_key.clone());
                        if let Some(conn) = bundle.connection.as_ref() {
                            if let Some(err_obj) = conn.last_error.as_ref() {
                                if let Some(msg) = err_obj.message.as_deref().filter(|m| !m.is_empty()) {
                                    let formatted = err_obj
                                        .code
                                        .as_deref()
                                        .filter(|c| !c.is_empty())
                                        .map(|c| format!("{c}: {msg}"))
                                        .unwrap_or_else(|| msg.to_string());
                                    show_banner(&app.window, &formatted);
                                }
                            }
                        }
                        app.last_actions = bundle.ui.as_ref().and_then(|ui| ui.actions.clone());
                        app.last_pending_raise_to = bundle
                            .game
                            .as_ref()
                            .and_then(|g| g.pending_raise_to)
                            .unwrap_or(0);
                        let match_widgets = app.match_widgets.clone();
                        update_ui(&app.window, &match_widgets, &bundle, &core, app.locale);
                    }
                }
            }
            Ok(None) => {}
            Err(err) => show_banner(&app.window, &err.to_string()),
        }

        glib::ControlFlow::Continue
    });
}

fn send_chat(state: &Rc<RefCell<AppState>>) {
    let entry = state.borrow().window.entry_chat();
    send_chat_from_entry(state, &entry);
}

fn send_chat_from_entry(state: &Rc<RefCell<AppState>>, entry: &gtk::Entry) {
    let mut app = state.borrow_mut();
    let text_value = entry.text().to_string();
    if text_value.trim().is_empty() {
        return;
    }
    let intent = AppIntent::with_payload(
        "send_chat",
        SendChatPayload {
            text: text_value.trim(),
        },
    );
    if dispatch_serialized(&mut app, &intent, None) {
        entry.set_text("");
    }
}

fn dispatch_serialized<T>(
    state: &mut AppState,
    intent: &AppIntent<T>,
    fallback_error: Option<&str>,
) -> bool
where
    T: serde::Serialize,
{
    let Some(json) = to_json(intent) else {
        show_banner(&state.window, text(state.locale, "serialize-error"));
        return false;
    };
    let Some(core) = state.core.clone() else {
        show_banner(&state.window, text(state.locale, "missing-core"));
        return false;
    };
    match core.dispatch(&json) {
        Ok(Some(response)) => {
            let message = parse_runtime_error(&response)
                .or(fallback_error.map(str::to_string))
                .unwrap_or(response);
            show_banner(&state.window, &message);
            set_status(&state.window, &message);
            false
        }
        Ok(None) => {
            hide_banner(&state.window);
            true
        }
        Err(err) => {
            let message = fallback_error
                .map(str::to_string)
                .unwrap_or_else(|| err.to_string());
            show_banner(&state.window, &message);
            set_status(&state.window, &message);
            false
        }
    }
}

fn process_event(app: &mut AppState, ev: &AppEvent) {
    if let Some(text_value) = event_text(ev, app.locale) {
        let css_class = match ev.kind.as_str() {
            "error" => "event-error",
            "system" | "replacement_invite" | "failover_promoted" | "failover_rejoined" => {
                "event-system"
            }
            _ => "event-chat",
        };
        for target_list in [&app.window.list_chat(), &app.match_widgets.chat_list] {
            let lbl = gtk::Label::new(Some(&text_value));
            lbl.set_halign(gtk::Align::Start);
            lbl.set_wrap(true);
            lbl.set_xalign(0.0);
            lbl.set_selectable(ev.kind == "replacement_invite");
            lbl.add_css_class(css_class);
            target_list.append(&lbl);
        }
        if matches!(
            ev.kind.as_str(),
            "error" | "system" | "replacement_invite" | "failover_promoted" | "failover_rejoined"
        ) {
            push_toast(&app.window, &text_value);
        }
        if let Some(adj) = app
            .window
            .list_chat()
            .parent()
            .and_then(|p| p.parent())
            .and_then(|p| p.downcast::<gtk::ScrolledWindow>().ok())
            .map(|sw| sw.vadjustment())
        {
            glib::timeout_add_local_once(
                std::time::Duration::from_millis(10),
                glib::clone!(
                    #[weak]
                    adj,
                    move || {
                        adj.set_value(adj.upper() - adj.page_size());
                    }
                ),
            );
        }
    }
}

fn load_css() {
    let provider = gtk::CssProvider::new();
    provider.load_from_data(include_str!("../style.css"));
    gtk::style_context_add_provider_for_display(
        &gtk::gdk::Display::default().expect("Could not connect to a display."),
        &provider,
        gtk::STYLE_PROVIDER_PRIORITY_APPLICATION,
    );
}

fn disable_session_actions(window: &window::TrucoWindow) {
    window.btn_start_demo().set_sensitive(false);
    window.btn_host_online().set_sensitive(false);
    window.btn_join_online().set_sensitive(false);
}

fn apply_locale(window: &window::TrucoWindow, locale: Locale) {
    window.set_title(Some(text(locale, "app-title")));
    window
        .lbl_header_title()
        .set_label(&text(locale, "app-title").to_uppercase());
    window
        .lbl_lobby_title()
        .set_label(text(locale, "app-title"));
    window
        .lbl_lobby_subtitle()
        .set_label(text(locale, "app-subtitle"));
    window
        .lbl_setup_title()
        .set_label(text(locale, "setup-title"));
    window.lbl_name_field().set_label(text(locale, "your-name"));
    window
        .lbl_players_field()
        .set_label(text(locale, "players"));
    window
        .lbl_language_field()
        .set_label(text(locale, "language"));
    window
        .lbl_relay_field()
        .set_label(text(locale, "relay-url"));
    window
        .lbl_transport_field()
        .set_label(text(locale, "transport-mode"));
    window
        .lbl_role_field()
        .set_label(text(locale, "desired-role"));
    window
        .btn_start_demo()
        .set_label(text(locale, "play-offline"));
    window
        .btn_host_online()
        .set_label(text(locale, "create-room"));
    window
        .btn_join_online()
        .set_label(text(locale, "join-room"));
    window.btn_copy_invite().set_label(text(locale, "copy-key"));
    window
        .btn_start_online_match()
        .set_label(text(locale, "start-match"));
    window
        .btn_leave_online()
        .set_label(text(locale, "leave-room"));
    window
        .btn_leave_match()
        .set_label(text(locale, "leave-match"));
    window
        .btn_back_lobby()
        .set_label(text(locale, "back-to-lobby"));
    window.btn_send_chat().set_label(text(locale, "send"));
    window.btn_banner_close().set_label(text(locale, "dismiss"));
    window
        .lbl_slots_title()
        .set_label(text(locale, "seats-title"));
    window
        .lbl_chat_title()
        .set_label(text(locale, "chat-title"));
    window
        .lbl_diagnostics_title()
        .set_label(text(locale, "diagnostics-title"));

    window
        .entry_player_name()
        .set_placeholder_text(Some(text(locale, "you")));
    window
        .entry_player_name()
        .set_tooltip_text(Some(text(locale, "your-name")));
    window
        .entry_relay_url()
        .set_placeholder_text(Some(text(locale, "relay-placeholder")));
    window
        .entry_relay_url()
        .set_tooltip_text(Some(text(locale, "relay-url")));
    window
        .entry_invite_key()
        .set_placeholder_text(Some(text(locale, "invite-placeholder")));
    window
        .entry_invite_key()
        .set_tooltip_text(Some(text(locale, "invite-key")));
    window
        .entry_chat()
        .set_placeholder_text(Some(text(locale, "chat-placeholder")));
    window
        .entry_chat()
        .set_tooltip_text(Some(text(locale, "chat-title")));
    window
        .btn_copy_invite()
        .set_tooltip_text(Some(text(locale, "copy-key")));
    window
        .btn_start_online_match()
        .set_tooltip_text(Some(text(locale, "start-match")));
    window
        .btn_leave_online()
        .set_tooltip_text(Some(text(locale, "leave-room")));
    window
        .btn_leave_match()
        .set_tooltip_text(Some(text(locale, "leave-match")));

    replace_dropdown_items(
        &window.dd_num_players(),
        &[
            &format!("2 {}", text(locale, "players").to_lowercase()),
            &format!("4 {}", text(locale, "players").to_lowercase()),
        ],
    );
    replace_dropdown_items(
        &window.dd_locale(),
        &["Português (pt-BR)", "English (en-US)"],
    );
    replace_dropdown_items(
        &window.dd_desired_role(),
        &["Auto", text(locale, "partner"), text(locale, "opponent")],
    );
    replace_dropdown_items(
        &window.dd_transport_mode(),
        &[
            text(locale, "transport-auto"),
            text(locale, "transport-direct"),
            text(locale, "transport-tailnet"),
            text(locale, "transport-relay"),
        ],
    );
}

fn selected_transport_mode(selected: u32) -> &'static str {
    match selected {
        1 => "tcp_tls",
        2 => "tailnet_tsnet_v1",
        3 => "relay_quic_v2",
        _ => "auto",
    }
}

fn show_banner(window: &window::TrucoWindow, message: &str) {
    window.lbl_banner().set_label(message);
    window.banner_revealer().set_reveal_child(true);
}

fn hide_banner(window: &window::TrucoWindow) {
    window.banner_revealer().set_reveal_child(false);
}

fn push_toast(window: &window::TrucoWindow, message: &str) {
    let toast = adw::Toast::new(message);
    toast.set_timeout(3);
    window.toast_overlay().add_toast(toast);
}

fn set_status(window: &window::TrucoWindow, text_value: &str) {
    window.lbl_status_chip().set_label(text_value);
    window.lbl_status_chip().set_tooltip_text(Some(text_value));
}

fn fallback_name(name: &str, locale: Locale) -> String {
    if name.trim().is_empty() {
        if locale == Locale::EnUs {
            "You".to_string()
        } else {
            "Você".to_string()
        }
    } else {
        name.trim().to_string()
    }
}

fn parse_runtime_error(response: &str) -> Option<String> {
    let value: RuntimeError = serde_json::from_str(response).ok()?;
    let message = value.message?.trim().to_string();
    if message.is_empty() {
        return None;
    }
    if let Some(code) = value
        .code
        .as_deref()
        .map(str::trim)
        .filter(|code| !code.is_empty())
    {
        return Some(format!("{code}: {message}"));
    }
    Some(message)
}

fn dispatch_game_action(
    window: &window::TrucoWindow,
    core: &TrucoCore,
    locale: Locale,
    action: &'static str,
    card_index: Option<usize>,
) {
    dispatch_game_action_with_options(window, core, locale, action, card_index, false);
}

fn dispatch_game_action_with_options(
    window: &window::TrucoWindow,
    core: &TrucoCore,
    locale: Locale,
    action: &'static str,
    card_index: Option<usize>,
    face_down: bool,
) {
    let intent = AppIntent::with_payload(
        "game_action",
        GameActionPayload {
            action,
            card_index,
            face_down: face_down.then_some(true),
        },
    );
    if let Some(json) = to_json(&intent) {
        match core.dispatch(&json) {
            Ok(Some(err_json)) => {
                let message = parse_runtime_error(&err_json)
                    .unwrap_or_else(|| text(locale, "connection-error").to_string());
                show_banner(window, &message);
                set_status(window, &message);
            }
            Ok(None) => {
                hide_banner(window);
            }
            Err(err) => {
                show_banner(window, &err.to_string());
            }
        }
    }
}

fn dispatch_new_hand(window: &window::TrucoWindow, core: &TrucoCore, locale: Locale) {
    let intent = AppIntent::without_payload("new_hand");
    if let Some(json) = to_json(&intent) {
        match core.dispatch(&json) {
            Ok(Some(err_json)) => {
                let message = parse_runtime_error(&err_json)
                    .unwrap_or_else(|| text(locale, "connection-error").to_string());
                show_banner(window, &message);
                set_status(window, &message);
            }
            Ok(None) => {
                hide_banner(window);
            }
            Err(err) => {
                show_banner(window, &err.to_string());
            }
        }
    }
}

fn clear_box(bx: &gtk::Box) {
    while let Some(child) = bx.first_child() {
        bx.remove(&child);
    }
}

fn clear_listbox(lb: &gtk::ListBox) {
    while let Some(child) = lb.first_child() {
        lb.remove(&child);
    }
}

fn replace_dropdown_items(dropdown: &gtk::DropDown, items: &[&str]) {
    let selected = dropdown.selected();
    let model = gtk::StringList::new(items);
    dropdown.set_model(Some(&model));
    let max_index = items.len().saturating_sub(1) as u32;
    dropdown.set_selected(selected.min(max_index));
}

#[derive(Debug, Deserialize)]
struct RuntimeError {
    code: Option<String>,
    message: Option<String>,
}

fn event_text(ev: &AppEvent, locale: Locale) -> Option<String> {
    let stamp = ev.timestamp.get(11..19).unwrap_or("--:--:--").to_string();
    match ev.kind.as_str() {
        "chat" => {
            let author = ev
                .payload
                .as_ref()
                .and_then(|p| p.get("author"))
                .and_then(|a| a.as_str())
                .unwrap_or("?");
            let msg = ev
                .payload
                .as_ref()
                .and_then(|p| p.get("text"))
                .and_then(|t| t.as_str())
                .unwrap_or("");
            Some(format!("[{stamp}] {author}: {msg}"))
        }
        "system" | "error" => {
            let code = ev
                .payload
                .as_ref()
                .and_then(|p| p.get("code"))
                .and_then(|c| c.as_str())
                .filter(|c| !c.is_empty());
            let body = ev
                .payload
                .as_ref()
                .and_then(|p| p.get("text").or_else(|| p.get("message")))
                .and_then(|t| t.as_str());
            match (code, body) {
                (Some(c), Some(b)) => Some(format!("[{stamp}] {c}: {b}")),
                (_, Some(b)) => Some(format!("[{stamp}] {b}")),
                _ => None,
            }
        }
        "failover_promoted" => Some(format!("[{stamp}] {}", text(locale, "failover-promoted"))),
        "failover_rejoined" => Some(format!("[{stamp}] {}", text(locale, "failover-rejoined"))),
        "replacement_invite" => ev
            .payload
            .as_ref()
            .and_then(|p| p.get("invite_key"))
            .and_then(|t| t.as_str())
            .map(|key| format!("[{stamp}] {}: {key}", text(locale, "replacement-invite"))),
        _ => None,
    }
}

fn localized_status(bundle: &SnapshotBundle, mode: &str, locale: Locale) -> String {
    if let Some(err) = bundle
        .connection
        .as_ref()
        .and_then(|conn| conn.last_error.as_ref())
        .and_then(|err| err.message.as_deref())
    {
        return err.to_string();
    }

    let base = bundle
        .connection
        .as_ref()
        .and_then(|conn| conn.status.as_deref())
        .map(|status| humanize_runtime_value(status, locale))
        .unwrap_or_else(|| humanize_mode(mode, locale));

    let mut parts = vec![base];
    if let Some(network) = bundle
        .connection
        .as_ref()
        .and_then(|conn| conn.network.as_ref())
    {
        if let Some(transport) = network.transport.as_deref() {
            parts.push(format!(
                "{} {}",
                text(locale, "transport"),
                humanize_runtime_value(transport, locale)
            ));
        }
        if let Some(version) = network.negotiated_protocol_version {
            parts.push(format!("{} v{version}", text(locale, "protocol")));
        }
    }

    parts.join(" • ")
}

fn humanize_mode(mode: &str, locale: Locale) -> String {
    match mode {
        "host_lobby" => text(locale, "host-room").to_string(),
        "client_lobby" => text(locale, "guest-room").to_string(),
        "offline_match" | "host_match" | "client_match" => text(locale, "start-match").to_string(),
        "idle" => text(locale, "table-ready").to_string(),
        other => humanize_runtime_value(other, locale),
    }
}

fn humanize_runtime_value(value: &str, locale: Locale) -> String {
    let lowered = value.trim();
    match (locale, lowered) {
        (_, "") => text(locale, "not-available").to_string(),
        (_, "auto") => "auto".to_string(),
        (Locale::PtBr, "connected") => "Conectado".to_string(),
        (Locale::EnUs, "connected") => "Connected".to_string(),
        (Locale::PtBr, "idle") => "Pronto".to_string(),
        (Locale::EnUs, "idle") => "Idle".to_string(),
        (Locale::PtBr, "tcp_tls") => "direto".to_string(),
        (Locale::EnUs, "tcp_tls") => "direct".to_string(),
        (Locale::PtBr, "relay_quic_v2") => "relay".to_string(),
        (Locale::EnUs, "relay_quic_v2") => "relay".to_string(),
        (_, other) => other
            .split('_')
            .map(|part| {
                let mut chars = part.chars();
                match chars.next() {
                    Some(first) => {
                        let mut word = first.to_uppercase().collect::<String>();
                        word.push_str(chars.as_str());
                        word
                    }
                    None => String::new(),
                }
            })
            .collect::<Vec<_>>()
            .join(" "),
    }
}

fn diagnostics_summary(bundle: &SnapshotBundle, locale: Locale) -> String {
    let backlog = bundle
        .diagnostics
        .as_ref()
        .and_then(|diag| diag.event_backlog)
        .unwrap_or(0);
    let mut parts = vec![format!("{} {backlog}", text(locale, "backlog"))];

    if let Some(network) = bundle
        .connection
        .as_ref()
        .and_then(|conn| conn.network.as_ref())
    {
        if let Some(transport) = network.transport.as_deref() {
            parts.push(format!(
                "{} {}",
                text(locale, "transport"),
                humanize_runtime_value(transport, locale)
            ));
        }
        if let Some(version) = network.negotiated_protocol_version {
            parts.push(format!("{} v{version}", text(locale, "protocol")));
        }
        if let Some(reason) = network
            .fallback_reason
            .as_deref()
            .filter(|value| !value.is_empty())
        {
            parts.push(format!("{} {}", text(locale, "fallback"), reason));
        }
        if let Some(status) = network
            .coordinator_status
            .as_deref()
            .filter(|value| !value.is_empty())
        {
            parts.push(format!(
                "{} {}",
                text(locale, "coordinator"),
                humanize_runtime_value(status, locale)
            ));
        }
    }

    parts.join(" • ")
}

fn diagnostics_log(bundle: &SnapshotBundle, locale: Locale) -> String {
    let entries = bundle
        .diagnostics
        .as_ref()
        .and_then(|diag| diag.event_log.as_ref())
        .map(|entries| entries.iter().rev().take(6).cloned().collect::<Vec<_>>())
        .unwrap_or_default();
    if entries.is_empty() {
        text(locale, "diagnostics-empty").to_string()
    } else {
        entries.into_iter().rev().collect::<Vec<_>>().join("\n")
    }
}

fn dispatch_inline_intent<T>(
    window: &window::TrucoWindow,
    core: &TrucoCore,
    locale: Locale,
    intent: &AppIntent<T>,
    success_message: Option<&str>,
    fallback_error: Option<&str>,
) where
    T: serde::Serialize,
{
    let Some(json) = to_json(intent) else {
        show_banner(window, text(locale, "serialize-error"));
        return;
    };

    match core.dispatch(&json) {
        Ok(Some(response)) => {
            let message = parse_runtime_error(&response)
                .or(fallback_error.map(str::to_string))
                .unwrap_or(response);
            show_banner(window, &message);
            set_status(window, &message);
        }
        Ok(None) => {
            hide_banner(window);
            if let Some(message) = success_message {
                push_toast(window, message);
            }
        }
        Err(err) => {
            let message = fallback_error
                .map(str::to_string)
                .unwrap_or_else(|| err.to_string());
            show_banner(window, &message);
            set_status(window, &message);
        }
    }
}

fn update_ui(
    window: &window::TrucoWindow,
    match_widgets: &MatchOverlayWidgets,
    bundle: &SnapshotBundle,
    core: &TrucoCore,
    locale: Locale,
) {
    let mode = bundle.mode.as_deref().unwrap_or("idle");
    let can_close_session = bundle
        .ui
        .as_ref()
        .and_then(|ui| ui.actions.as_ref())
        .map(|actions| actions.can_close_session)
        .unwrap_or(false);
    set_status(window, &localized_status(bundle, mode, locale));
    window.btn_leave_online().set_sensitive(can_close_session);
    window.btn_leave_match().set_sensitive(can_close_session);

    if mode == "offline_match"
        || mode == "host_match"
        || mode == "client_match"
        || mode == "match_over"
    {
        window.main_stack().set_visible_child_name("game");
        if let Some(ref snap) = bundle.game {
            let actions = bundle.ui.as_ref().and_then(|ui| ui.actions.as_ref());
            let slots = bundle
                .ui
                .as_ref()
                .and_then(|ui| ui.lobby_slots.as_deref())
                .unwrap_or(&[]);
            update_game_ui(
                window,
                match_widgets,
                snap,
                actions,
                core,
                locale,
                mode,
                slots,
            );
        }
    } else if mode == "host_lobby" || mode == "client_lobby" {
        window.game_over_overlay().set_visible(false);
        window.trick_end_overlay().set_visible(false);
        window.main_stack().set_visible_child_name("online_lobby");
        update_lobby_ui(window, bundle, core, locale, mode);
    } else {
        reset_last_scores();
        window.game_over_overlay().set_visible(false);
        window.trick_end_overlay().set_visible(false);
        match_widgets.chat_panel.set_visible(false);
        window.main_stack().set_visible_child_name("lobby");
    }
}

fn update_lobby_ui(
    window: &window::TrucoWindow,
    bundle: &SnapshotBundle,
    core: &TrucoCore,
    locale: Locale,
    mode: &str,
) {
    window
        .lbl_online_status()
        .set_label(if mode == "host_lobby" {
            text(locale, "host-room")
        } else {
            text(locale, "guest-room")
        });
    window
        .lbl_diagnostics_summary()
        .set_label(&diagnostics_summary(bundle, locale));
    window
        .lbl_diagnostics_log()
        .set_label(&diagnostics_log(bundle, locale));

    if let Some(lobby) = &bundle.lobby {
        let slot_states = bundle
            .ui
            .as_ref()
            .and_then(|ui| ui.lobby_slots.as_ref())
            .cloned()
            .unwrap_or_default();
        let occupied = if !slot_states.is_empty() {
            slot_states.iter().filter(|slot| slot.is_occupied).count()
        } else {
            lobby
                .slots
                .as_ref()
                .map(|slots| slots.iter().filter(|name| !name.is_empty()).count())
                .unwrap_or(0)
        };
        let needed = lobby
            .num_players
            .map(|count| count.max(1) as usize)
            .or_else(|| {
                if slot_states.is_empty() {
                    lobby.slots.as_ref().map(|slots| slots.len().max(1))
                } else {
                    Some(slot_states.len().max(1))
                }
            })
            .unwrap_or(1);

        if let Some(key) = &lobby.invite_key {
            window
                .lbl_invite_key_display()
                .set_label(&format!("{}: {key}", text(locale, "invite-key")));
            window.btn_copy_invite().set_sensitive(true);
        } else {
            window.lbl_invite_key_display().set_label(&format!(
                "{}: ({})",
                text(locale, "invite-key"),
                text(locale, "guest-key")
            ));
            window.btn_copy_invite().set_sensitive(false);
        }
        window.lbl_online_meta().set_label(&format!(
            "{} {occupied}/{needed} • {}",
            text(locale, "occupancy"),
            diagnostics_summary(bundle, locale)
        ));

        clear_listbox(&window.list_slots());

        if !slot_states.is_empty() {
            for slot in &slot_states {
                append_slot_state_row(window, core, slot, locale);
            }
        } else if let Some(slots) = &lobby.slots {
            for (i, name) in slots.iter().enumerate() {
                let connected = lobby
                    .connected_seats
                    .as_ref()
                    .and_then(|m| m.get(&i.to_string()).copied())
                    .unwrap_or(false);
                let display = if name.is_empty() {
                    text(locale, "waiting-seat").to_string()
                } else {
                    name.clone()
                };
                let mut meta = Vec::new();
                if i as i32 == lobby.host_seat.unwrap_or(0) {
                    meta.push(text(locale, "host-tag").to_string());
                }
                if !name.is_empty() && !connected {
                    meta.push(text(locale, "offline-tag").to_string());
                }
                if Some(i as i32) == lobby.assigned_seat {
                    meta.push(text(locale, "local-tag").to_string());
                }
                append_basic_slot_row(window, i, &display, &meta.join(" • "));
            }
        }

        let can_start = mode == "host_lobby" && occupied >= needed;
        window
            .btn_start_online_match()
            .set_visible(mode == "host_lobby");
        window.btn_start_online_match().set_sensitive(can_start);
        window.btn_start_online_match().set_label(&format!(
            "{} · {occupied}/{needed}",
            text(locale, "start-match")
        ));
        window
            .btn_start_online_match()
            .set_tooltip_text(Some(if can_start {
                text(locale, "start-match")
            } else {
                text(locale, "occupancy")
            }));
        return;
    }

    window
        .btn_start_online_match()
        .set_visible(mode == "host_lobby");
    window.btn_start_online_match().set_sensitive(false);
    window
        .lbl_online_meta()
        .set_label(&diagnostics_summary(bundle, locale));
}

fn append_slot_state_row(
    window: &window::TrucoWindow,
    core: &TrucoCore,
    slot: &models::LobbySlotState,
    locale: Locale,
) {
    let display = slot
        .name
        .as_deref()
        .filter(|name| !name.is_empty())
        .unwrap_or(text(locale, "waiting-seat"));
    let mut meta = Vec::new();
    if slot.is_host {
        meta.push(text(locale, "host-tag").to_string());
    }
    if slot.is_occupied && !slot.is_connected && !slot.is_local {
        meta.push(text(locale, "offline-tag").to_string());
    }
    if slot.is_local {
        meta.push(text(locale, "local-tag").to_string());
    }
    if let Some(status) = slot.status.as_deref().filter(|value| !value.is_empty()) {
        meta.push(humanize_runtime_value(status, locale));
    }

    let row = build_slot_row(slot.seat as usize, display, &meta.join(" • "));

    if slot.can_request_replacement && !slot.is_local {
        let btn_invite = gtk::Button::with_label(text(locale, "replacement-invite"));
        btn_invite.add_css_class("pill-button");
        btn_invite.set_tooltip_text(Some(text(locale, "replacement-tip")));
        let window_clone = window.clone();
        let core_inv = core.clone();
        let target_seat = slot.seat as usize;
        btn_invite.connect_clicked(move |_| {
            let intent = AppIntent::with_payload(
                "request_replacement_invite",
                ReplacementInvitePayload { target_seat },
            );
            dispatch_inline_intent(
                &window_clone,
                &core_inv,
                locale,
                &intent,
                Some(text(locale, "replacement-created")),
                Some(text(locale, "connection-error")),
            );
        });
        row.append(&btn_invite);
    }

    if slot.can_vote_host && !slot.is_local {
        let btn_vote = gtk::Button::with_label(text(locale, "vote-host"));
        btn_vote.add_css_class("pill-button");
        btn_vote.set_tooltip_text(Some(text(locale, "vote-host-tip")));
        let window_clone = window.clone();
        let core_vote = core.clone();
        let candidate_seat = slot.seat as usize;
        btn_vote.connect_clicked(move |_| {
            let intent = AppIntent::with_payload("vote_host", HostVotePayload { candidate_seat });
            dispatch_inline_intent(
                &window_clone,
                &core_vote,
                locale,
                &intent,
                Some(text(locale, "host-vote-sent")),
                Some(text(locale, "connection-error")),
            );
        });
        row.append(&btn_vote);
    }

    let lb_row = gtk::ListBoxRow::new();
    lb_row.set_child(Some(&row));
    window.list_slots().append(&lb_row);
}

fn append_basic_slot_row(
    window: &window::TrucoWindow,
    seat_index: usize,
    display: &str,
    meta: &str,
) {
    let row = build_slot_row(seat_index, display, meta);
    let lb_row = gtk::ListBoxRow::new();
    lb_row.set_child(Some(&row));
    window.list_slots().append(&lb_row);
}

fn build_slot_row(seat_index: usize, display: &str, meta: &str) -> gtk::Box {
    let row = gtk::Box::new(gtk::Orientation::Horizontal, 10);
    row.set_halign(gtk::Align::Fill);
    row.set_hexpand(true);
    row.add_css_class("slot-row");

    let details = gtk::Box::new(gtk::Orientation::Vertical, 4);
    details.set_hexpand(true);

    let name_lbl = gtk::Label::new(Some(&format!("#{} {}", seat_index + 1, display)));
    name_lbl.set_hexpand(true);
    name_lbl.set_xalign(0.0);
    name_lbl.add_css_class("slot-name");
    details.append(&name_lbl);

    if !meta.is_empty() {
        let meta_lbl = gtk::Label::new(Some(meta));
        meta_lbl.set_xalign(0.0);
        meta_lbl.set_wrap(true);
        meta_lbl.add_css_class("slot-meta");
        details.append(&meta_lbl);
    }

    row.append(&details);
    row
}

fn update_game_ui(
    window: &window::TrucoWindow,
    snapshot: &GameSnapshot,
    actions: Option<&ActionSnapshot>,
    core: &TrucoCore,
    locale: Locale,
    mode: &str,
    slots: &[models::LobbySlotState],
) {
thread_local! {
    static LAST_SCORES: std::cell::Cell<(i32, i32)> = const { std::cell::Cell::new((0, 0)) };
}

fn reset_last_scores() {
    LAST_SCORES.with(|c| c.set((0, 0)));
}

fn update_game_ui(
    window: &window::TrucoWindow,
    match_widgets: &MatchOverlayWidgets,
    snapshot: &GameSnapshot,
    actions: Option<&ActionSnapshot>,
    core: &TrucoCore,
    locale: Locale,
    mode: &str,
    slots: &[models::LobbySlotState],
) {
    let local_idx = actions
        .map(|a| a.local_player_id)
        .or(snapshot.current_player_idx)
        .unwrap_or(0);
    let my_team = actions.map(|a| a.local_team).unwrap_or_else(|| {
        snapshot
            .players
            .as_ref()
            .and_then(|p| p.iter().find(|pl| pl.id == local_idx))
            .map(|pl| pl.team)
            .unwrap_or(0)
    });
    let opp_team = if my_team == 0 { 1 } else { 0 };
    let n = snapshot.num_players.unwrap_or(2).max(2);
    let is_online = mode == "host_match" || mode == "client_match";

    if snapshot.match_finished == Some(true) {
        window.game_over_overlay().set_visible(true);
        if snapshot.winner_team == Some(my_team) {
            window.lbl_winner().set_label(text(locale, "victory"));
        } else {
            window.lbl_winner().set_label(text(locale, "defeat"));
        }
    } else {
        window.game_over_overlay().set_visible(false);
    }

    let hud_box = window.hud_box();
    clear_box(&hud_box);

    clear_box(&match_widgets.logs_box);
    if let Some(logs) = &snapshot.logs {
        let recent = if logs.len() > 6 {
            &logs[logs.len() - 6..]
        } else {
            logs.as_slice()
        };
        for entry in recent {
            let lbl = gtk::Label::new(Some(entry));
            lbl.add_css_class("log-entry");
            lbl.set_halign(gtk::Align::End);
            lbl.set_wrap(true);
            match_widgets.logs_box.append(&lbl);
        }
    }

    let has_cpu_partner = n == 4
        && snapshot
            .players
            .as_ref()
            .map(|players| {
                players
                    .iter()
                    .any(|p| p.id != local_idx && p.team == my_team && p.cpu == Some(true))
            })
            .unwrap_or(false);
    match_widgets.chat_panel.set_visible(is_online || has_cpu_partner);
    clear_box(&match_widgets.quick_replies_box);
    if has_cpu_partner {
        let chips: [&str; 4] = if locale == Locale::EnUs {
            ["Got anything?", "I'm strong", "I'm weak", "Call truco"]
        } else {
            ["Tem algo?", "Tô forte", "Tô fraco", "Pede truco"]
        };
        for chip_msg in chips {
            let btn = gtk::Button::with_label(chip_msg);
            btn.add_css_class("pill-button");
            let win_c = window.clone();
            let core_c = core.clone();
            let msg_owned = chip_msg.to_string();
            btn.connect_clicked(move |_| {
                let intent = AppIntent::with_payload(
                    "send_chat",
                    SendChatPayload { text: &msg_owned },
                );
                dispatch_inline_intent(&win_c, &core_c, locale, &intent, None, None);
            });
            match_widgets.quick_replies_box.append(&btn);
        }
    }

    let us = snapshot
        .match_points
        .as_ref()
        .and_then(|p| p.get(&my_team.to_string()).copied())
        .unwrap_or(0);
    let them = snapshot
        .match_points
        .as_ref()
        .and_then(|p| p.get(&opp_team.to_string()).copied())
        .unwrap_or(0);
    let stake = snapshot
        .current_hand
        .as_ref()
        .and_then(|h| h.stake)
        .unwrap_or(1);
    let round = snapshot
        .current_hand
        .as_ref()
        .and_then(|h| h.round)
        .unwrap_or(1)
        .clamp(1, 3);

    let (prev_us, prev_them) = LAST_SCORES.with(|c| {
        let prev = c.get();
        c.set((us, them));
        prev
    });

    let score_us = build_score_hud_card(text(locale, "us"), us, prev_us, true);

    let mid_box = gtk::Box::new(gtk::Orientation::Vertical, 4);
    mid_box.set_halign(gtk::Align::Center);

    let stake_lbl = gtk::Label::new(None);
    stake_lbl.set_markup(&format!(
        "<span size='large'><b>{}</b></span>\n<span size='28000' color='#ffcc00'><b>{}</b></span>",
        glib::markup_escape_text(text(locale, "stake")),
        stake
    ));
    stake_lbl.set_justify(gtk::Justification::Center);
    stake_lbl.add_css_class("stake-badge");
    mid_box.append(&stake_lbl);

    let ladder = gtk::Box::new(gtk::Orientation::Horizontal, 4);
    ladder.set_halign(gtk::Align::Center);
    for &level in &[1, 3, 6, 9, 12] {
        let label = match level {
            1 => "1",
            3 => "T",
            6 => "6",
            9 => "9",
            _ => "12",
        };
        let l = gtk::Label::new(Some(label));
        l.add_css_class(if stake >= level {
            "ladder-active"
        } else {
            "ladder-dim"
        });
        ladder.append(&l);
    }
    mid_box.append(&ladder);

    let round_lbl = gtk::Label::new(Some(&format!("{round}/3")));
    round_lbl.add_css_class("turn-pill");
    mid_box.append(&round_lbl);

    if let Some(tp) = snapshot.turn_player {
        if let Some(players) = &snapshot.players {
            if let Some(turn_p) = players.iter().find(|p| p.id == tp) {
                let turn_lbl =
                    gtk::Label::new(Some(&format!("{} {}", text(locale, "turn"), turn_p.name)));
                turn_lbl.add_css_class("turn-pill");
                mid_box.append(&turn_lbl);
            }
        }
    }

    let score_them = build_score_hud_card(text(locale, "them"), them, prev_them, false);

    hud_box.append(&score_us);
    hud_box.append(&mid_box);
    hud_box.append(&score_them);

    let opp_box = window.opponent_box();
    clear_box(&opp_box);
    let left_box = window.left_player_box();
    clear_box(&left_box);
    let right_box = window.right_player_box();
    clear_box(&right_box);

    if let Some(players) = &snapshot.players {
        let top_offset = if n == 4 { 2 } else { 1 };
        let top_id = (local_idx + top_offset).rem_euclid(n);
        if let Some(top) = players.iter().find(|p| p.id == top_id) {
            let top_piles = trick_piles_for_player(snapshot, top.id);
            render_opponent(
                &opp_box,
                top,
                snapshot.turn_player == Some(top.id),
                false,
                my_team,
                &top_piles,
                snapshot,
                locale,
            );
        }

        if n == 4 {
            let right_id = (local_idx + 1).rem_euclid(4);
            if let Some(right) = players.iter().find(|p| p.id == right_id) {
                let right_piles = trick_piles_for_player(snapshot, right.id);
                render_opponent(
                    &right_box,
                    right,
                    snapshot.turn_player == Some(right.id),
                    true,
                    my_team,
                    &right_piles,
                    snapshot,
                    locale,
                );
            }
            let left_id = (local_idx + 3).rem_euclid(4);
            if let Some(left) = players.iter().find(|p| p.id == left_id) {
                let left_piles = trick_piles_for_player(snapshot, left.id);
                render_opponent(
                    &left_box,
                    left,
                    snapshot.turn_player == Some(left.id),
                    true,
                    my_team,
                    &left_piles,
                    snapshot,
                    locale,
                );
            }
        }
    }

    let center_box = window.center_box();
    clear_box(&center_box);
    if let Some(hand) = &snapshot.current_hand {
        let vira_stack = gtk::Box::new(gtk::Orientation::Vertical, 8);
        vira_stack.append(&gtk::Label::new(Some(text(locale, "vira"))));
        if let Some(vira) = &hand.vira {
            vira_stack.append(&create_card_widget(Some(vira), locale));
        }
        center_box.append(&vira_stack);

        let played_box = gtk::Box::new(gtk::Orientation::Horizontal, -30);
        played_box.set_size_request(180, 160);
        played_box.set_valign(gtk::Align::Center);
        played_box.set_halign(gtk::Align::Center);
        if let Some(rounds) = &hand.round_cards {
            for playing in rounds {
                let col = gtk::Box::new(gtk::Orientation::Vertical, 4);
                let pname = snapshot
                    .players
                    .as_ref()
                    .and_then(|p| p.iter().find(|pl| pl.id == playing.player_id))
                    .map(|pl| pl.name.as_str())
                    .unwrap_or("?");
                col.append(&gtk::Label::new(Some(pname)));
                let is_face_down =
                    playing.face_down == Some(true) || playing.card.rank.is_empty();
                let card_widget = if is_face_down {
                    let hidden = create_card_widget(None, locale);
                    hidden.set_tooltip_text(Some(text(locale, "face-down-card")));
                    hidden
                } else {
                    create_card_widget(Some(&playing.card), locale)
                };
                col.append(&card_widget);
                played_box.append(&col);
            }
        }
        center_box.append(&played_box);

        let manilha_stack = gtk::Box::new(gtk::Orientation::Vertical, 8);
        manilha_stack.append(&gtk::Label::new(Some(text(locale, "manilha"))));
        if let Some(m) = &hand.manilha {
            let m_lbl = gtk::Label::new(None);
            m_lbl.set_size_request(86, 124);
            m_lbl.set_markup(&format!(
                "<span size='34000'><b>{}</b></span>",
                glib::markup_escape_text(m)
            ));
            m_lbl.add_css_class("manilha-area");
            m_lbl.add_css_class("manilha-glow");
            manilha_stack.append(&m_lbl);
        }
        center_box.append(&manilha_stack);
    }

    let bottom_box = window.bottom_box();
    clear_box(&bottom_box);

    let match_over = snapshot.match_finished.unwrap_or(false);
    let can_play = actions.map(|a| a.can_play_card).unwrap_or(
        snapshot.turn_player == Some(local_idx) && snapshot.pending_raise_for.unwrap_or(-1) == -1,
    );
    let is_mao_de_ferro = snapshot
        .current_hand
        .as_ref()
        .and_then(|h| h.is_mao_de_ferro)
        .unwrap_or(false);
    let mao_de_onze_pending = snapshot
        .current_hand
        .as_ref()
        .and_then(|h| h.mao_de_onze_pending)
        .unwrap_or(false);
    let mao_de_onze_team = snapshot
        .current_hand
        .as_ref()
        .and_then(|h| h.mao_de_onze_team)
        .unwrap_or(-1);
    let can_face_down = actions
        .map(|a| a.can_play_face_down)
        .unwrap_or(round >= 2 && !is_mao_de_ferro);
    let can_raise = actions.map(|a| a.can_ask_or_raise).unwrap_or(false);
    let must_respond = actions
        .map(|a| a.must_respond)
        .unwrap_or(snapshot.pending_raise_for.unwrap_or(-1) == my_team);
    let can_accept = actions.map(|a| a.can_accept).unwrap_or(must_respond);
    let can_refuse = actions.map(|a| a.can_refuse).unwrap_or(must_respond);
    let can_start_new_hand = !match_over && actions.map(|a| a.can_new_hand).unwrap_or(false);

    if !match_over {
        let action_box = gtk::Box::new(gtk::Orientation::Horizontal, 16);
        action_box.set_halign(gtk::Align::Center);

        if can_start_new_hand {
            let btn_new_hand = gtk::Button::with_label(text(locale, "new-hand"));
            btn_new_hand.add_css_class("pill-button");
            let win_n = window.clone();
            let core_n = core.clone();
            btn_new_hand.connect_clicked(move |_| dispatch_new_hand(&win_n, &core_n, locale));
            action_box.append(&btn_new_hand);
        }

        if mao_de_onze_pending {
            let mao_box = gtk::Box::new(gtk::Orientation::Vertical, 8);
            mao_box.set_halign(gtk::Align::Center);
            mao_box.add_css_class("dispute-banner");
            if must_respond && mao_de_onze_team == my_team {
                let title = gtk::Label::new(Some(text(locale, "mao11-title")));
                title.add_css_class("dispute-banner-title");
                let sub = gtk::Label::new(Some(text(locale, "mao11-sub")));
                sub.set_wrap(true);
                mao_box.append(&title);
                mao_box.append(&sub);
                let row = gtk::Box::new(gtk::Orientation::Horizontal, 10);
                row.set_halign(gtk::Align::Center);
                if can_accept {
                    let btn_a = gtk::Button::with_label(text(locale, "mao11-play"));
                    btn_a.add_css_class("btn-accept");
                    let win_a = window.clone();
                    let core_a = core.clone();
                    btn_a.connect_clicked(move |_| {
                        dispatch_game_action(&win_a, &core_a, locale, "accept", None)
                    });
                    row.append(&btn_a);
                }
                if can_refuse {
                    let btn_r = gtk::Button::with_label(text(locale, "mao11-fold"));
                    btn_r.add_css_class("btn-refuse");
                    let win_r = window.clone();
                    let core_r = core.clone();
                    btn_r.connect_clicked(move |_| {
                        dispatch_game_action(&win_r, &core_r, locale, "refuse", None)
                    });
                    row.append(&btn_r);
                }
                mao_box.append(&row);
            } else {
                let title = gtk::Label::new(Some(text(locale, "mao11-waiting")));
                title.add_css_class("dispute-banner-title");
                mao_box.append(&title);
            }
            action_box.append(&mao_box);
        } else if must_respond {
            let current_stake = snapshot
                .current_hand
                .as_ref()
                .and_then(|h| h.stake)
                .unwrap_or(1);
            let pending_to = snapshot
                .pending_raise_to
                .filter(|&v| v > 0)
                .unwrap_or_else(|| next_stake(current_stake));
            let next_to = next_stake(pending_to);
            let can_escalate = can_raise && pending_to < MATCH_TARGET_POINTS && next_to > pending_to;

            let dispute_box = gtk::Box::new(gtk::Orientation::Vertical, 8);
            dispute_box.set_halign(gtk::Align::Center);
            dispute_box.add_css_class("dispute-banner");

            let dispute_title = gtk::Label::new(Some(&format!(
                "🔥 {} ({})",
                if locale == Locale::EnUs {
                    "TRUCO IN DISPUTE"
                } else {
                    "TRUCO EM DISPUTA"
                },
                pending_to
            )));
            dispute_title.add_css_class("dispute-banner-title");
            dispute_box.append(&dispute_title);

            let dispute_actions = gtk::Box::new(gtk::Orientation::Horizontal, 10);
            dispute_actions.set_halign(gtk::Align::Center);

            if can_accept {
                let btn_accept = gtk::Button::with_label(&format!(
                    "[A] {} ({})",
                    text(locale, "accept"),
                    pending_to
                ));
                btn_accept.add_css_class("btn-accept");
                let win_a = window.clone();
                let core_a = core.clone();
                btn_accept.connect_clicked(move |_| {
                    dispatch_game_action(&win_a, &core_a, locale, "accept", None)
                });
                dispute_actions.append(&btn_accept);
            }

            if can_escalate {
                let raise_verb = if locale == Locale::EnUs {
                    "RAISE"
                } else {
                    "SUBIR"
                };
                let btn_raise = gtk::Button::with_label(&format!(
                    "[T] {} ({} {})",
                    raise_verb,
                    raise_label_for(next_to, locale),
                    next_to
                ));
                btn_raise.add_css_class("btn-truco");
                let win_r = window.clone();
                let core_r = core.clone();
                btn_raise.connect_clicked(move |_| {
                    dispatch_game_action(&win_r, &core_r, locale, "truco", None)
                });
                dispute_actions.append(&btn_raise);
            }

            if can_refuse {
                let btn_refuse =
                    gtk::Button::with_label(&format!("[R] {}", text(locale, "fold")));
                btn_refuse.add_css_class("btn-refuse");
                let win_f = window.clone();
                let core_f = core.clone();
                btn_refuse.connect_clicked(move |_| {
                    dispatch_game_action(&win_f, &core_f, locale, "refuse", None)
                });
                dispute_actions.append(&btn_refuse);
            }

            dispute_box.append(&dispute_actions);
            action_box.append(&dispute_box);
        } else {
            if is_mao_de_ferro {
                let ferro_box = gtk::Box::new(gtk::Orientation::Vertical, 4);
                ferro_box.set_halign(gtk::Align::Center);
                ferro_box.add_css_class("dispute-banner");
                let ferro_title = gtk::Label::new(Some(text(locale, "mao-ferro-title")));
                ferro_title.add_css_class("dispute-banner-title");
                let ferro_sub = gtk::Label::new(Some(text(locale, "mao-ferro-sub")));
                ferro_box.append(&ferro_title);
                ferro_box.append(&ferro_sub);
                action_box.append(&ferro_box);
            }
            if can_raise {
                let current_stake = snapshot
                    .current_hand
                    .as_ref()
                    .and_then(|h| h.stake)
                    .unwrap_or(1);
                let btn_truco = gtk::Button::with_label(&format!(
                    "[T] {}",
                    raise_label_for(next_stake(current_stake), locale)
                ));
                btn_truco.add_css_class("btn-truco");
                if us >= 11 {
                    btn_truco.set_tooltip_text(Some(text(locale, "truco-11-warning")));
                }
                let win_t = window.clone();
                let core_t = core.clone();
                btn_truco.connect_clicked(move |_| {
                    dispatch_game_action(&win_t, &core_t, locale, "truco", None)
                });
                action_box.append(&btn_truco);
            }
        }

        bottom_box.append(&action_box);
    }

    append_match_slot_actions(window, &bottom_box, core, locale, mode, slots);

    if can_play && !match_over {
        let lbl = gtk::Label::new(Some(text(locale, "your-turn")));
        lbl.add_css_class("turn-pill");
        bottom_box.append(&lbl);
    }

    if let Some(logs) = &snapshot.logs {
        let updates = gtk::Box::new(gtk::Orientation::Vertical, 4);
        updates.set_halign(gtk::Align::Center);
        let title = gtk::Label::new(Some(text(locale, "updates")));
        title.add_css_class("section-title");
        updates.append(&title);
        for line in logs.iter().rev().take(3).rev() {
            let lbl = gtk::Label::new(Some(line));
            lbl.set_wrap(true);
            lbl.add_css_class("muted");
            updates.append(&lbl);
        }
        bottom_box.append(&updates);
    }

    if let Some(players) = &snapshot.players {
        if let Some(me) = players.iter().find(|p| p.id == local_idx) {
            let name_row = gtk::Box::new(gtk::Orientation::Horizontal, 8);
            name_row.set_halign(gtk::Align::Center);
            name_row.append(&gtk::Label::new(Some(&me.name.to_uppercase())));
            let team_lbl =
                gtk::Label::new(Some(&format!("{} {}", text(locale, "team"), me.team + 1)));
            team_lbl.add_css_class(if me.team == my_team {
                "team-badge-us"
            } else {
                "team-badge-them"
            });
            name_row.append(&team_lbl);
            bottom_box.append(&name_row);

            let my_piles = trick_piles_for_player(snapshot, me.id);
            if !my_piles.is_empty() {
                bottom_box.append(&monte_piles_widget(&my_piles, gtk::Align::Center, locale));
            }

            let my_hand = gtk::Box::new(gtk::Orientation::Horizontal, 16);
            if let Some(cards) = &me.hand {
                for (idx, c) in cards.iter().enumerate() {
                    let hidden_own = is_mao_de_ferro || c.rank.is_empty();
                    let card_widget = if hidden_own {
                        let hidden = create_card_widget(None, locale);
                        hidden.set_tooltip_text(Some(text(locale, "hidden-card")));
                        hidden
                    } else {
                        create_card_widget(Some(c), locale)
                    };
                    if can_play {
                        card_widget.add_css_class("card-clickable");
                        let gesture = gtk::GestureClick::new();
                        let win_clone = window.clone();
                        let core_clone = core.clone();
                        gesture.connect_pressed(move |_, _, _, _| {
                            dispatch_game_action(&win_clone, &core_clone, locale, "play", Some(idx));
                        });
                        card_widget.add_controller(gesture);
                        if can_face_down && !hidden_own {
                            let win_down = window.clone();
                            let core_down = core.clone();
                            let face_down = gtk::Button::with_label(text(locale, "face-down"));
                            face_down.add_css_class("pill-button");
                            face_down.connect_clicked(move |_| {
                                dispatch_game_action_with_options(
                                    &win_down,
                                    &core_down,
                                    locale,
                                    "play",
                                    Some(idx),
                                    true,
                                )
                            });
                            let card_stack = gtk::Box::new(gtk::Orientation::Vertical, 4);
                            card_stack.append(&card_widget);
                            card_stack.append(&face_down);
                            my_hand.append(&card_stack);
                            continue;
                        }
                    } else {
                        card_widget.set_sensitive(false);
                    }
                    my_hand.append(&card_widget);
                }
            }
            bottom_box.append(&my_hand);
        }
    }
}

fn append_match_slot_actions(
    window: &window::TrucoWindow,
    bottom_box: &gtk::Box,
    core: &TrucoCore,
    locale: Locale,
    mode: &str,
    slots: &[models::LobbySlotState],
) {
    if mode != "host_match" && mode != "client_match" {
        return;
    }
    let actionable: Vec<&models::LobbySlotState> = slots
        .iter()
        .filter(|slot| !slot.is_local && (slot.can_vote_host || slot.can_request_replacement))
        .collect();
    if actionable.is_empty() {
        return;
    }

    let group = gtk::Box::new(gtk::Orientation::Vertical, 8);
    group.set_halign(gtk::Align::Center);
    let title = gtk::Label::new(Some(text(locale, "seats-title")));
    title.add_css_class("section-title");
    group.append(&title);

    for slot in actionable {
        let display = slot
            .name
            .as_deref()
            .filter(|name| !name.is_empty())
            .unwrap_or(text(locale, "waiting-seat"));
        let meta = slot
            .status
            .as_deref()
            .filter(|value| !value.is_empty())
            .map(|status| humanize_runtime_value(status, locale))
            .unwrap_or_else(|| {
                if slot.is_connected {
                    text(locale, "online-room").to_string()
                } else {
                    text(locale, "offline-tag").to_string()
                }
            });
        let row = build_slot_row(slot.seat.max(0) as usize, display, &meta);

        if slot.can_request_replacement {
            let btn_invite = gtk::Button::with_label(text(locale, "replacement-invite"));
            btn_invite.add_css_class("pill-button");
            btn_invite.set_tooltip_text(Some(text(locale, "replacement-tip")));
            let window_clone = window.clone();
            let core_inv = core.clone();
            let target_seat = slot.seat.max(0) as usize;
            btn_invite.connect_clicked(move |_| {
                let intent = AppIntent::with_payload(
                    "request_replacement_invite",
                    ReplacementInvitePayload { target_seat },
                );
                dispatch_inline_intent(
                    &window_clone,
                    &core_inv,
                    locale,
                    &intent,
                    Some(text(locale, "replacement-created")),
                    Some(text(locale, "connection-error")),
                );
            });
            row.append(&btn_invite);
        }

        if slot.can_vote_host {
            let btn_vote = gtk::Button::with_label(text(locale, "vote-host"));
            btn_vote.add_css_class("pill-button");
            btn_vote.set_tooltip_text(Some(text(locale, "vote-host-tip")));
            let window_clone = window.clone();
            let core_vote = core.clone();
            let candidate_seat = slot.seat.max(0) as usize;
            btn_vote.connect_clicked(move |_| {
                let intent =
                    AppIntent::with_payload("vote_host", HostVotePayload { candidate_seat });
                dispatch_inline_intent(
                    &window_clone,
                    &core_vote,
                    locale,
                    &intent,
                    Some(text(locale, "host-vote-sent")),
                    Some(text(locale, "connection-error")),
                );
            });
            row.append(&btn_vote);
        }

        group.append(&row);
    }

    bottom_box.append(&group);
}

fn render_opponent(
    container: &gtk::Box,
    player: &models::Player,
    is_turn: bool,
    vertical_cards: bool,
    my_team: i32,
    trick_piles: &[models::TrickPile],
    snap: &GameSnapshot,
    locale: Locale,
) {
    let badge = role_badge_for(player.id, snap);
    let mut name_text = String::new();
    if let Some(b) = &badge {
        name_text.push_str(b);
        name_text.push(' ');
    }
    name_text.push_str(&player.name.to_uppercase());
    if player.cpu == Some(true) {
        if is_turn {
            name_text.push_str(" ⟳");
        } else {
            name_text.push_str(if player.provisional_cpu == Some(true) {
                " 🤖*"
            } else {
                " 🤖"
            });
        }
    }
    if is_turn && player.cpu != Some(true) {
        name_text.push_str(" ◀");
    }
    let name_lbl = gtk::Label::new(Some(&name_text));
    name_lbl.add_css_class(if is_turn {
        "opponent-pill-active"
    } else {
        "opponent-pill"
    });
    container.append(&name_lbl);

    let team_lbl = gtk::Label::new(Some(&format!(
        "{} {}",
        text(locale, "team"),
        player.team + 1
    )));
    team_lbl.add_css_class(if player.team == my_team {
        "team-badge-us"
    } else {
        "team-badge-them"
    });
    container.append(&team_lbl);

    let relation_lbl = gtk::Label::new(Some(if player.team == my_team {
        text(locale, "partner")
    } else {
        text(locale, "opponent")
    }));
    relation_lbl.add_css_class("team-role-pill");
    container.append(&relation_lbl);

    let reveal_partner_hand = player.team == my_team
        && snap.num_players.unwrap_or(2) == 4
        && snap
            .current_hand
            .as_ref()
            .and_then(|h| h.is_mao_de_onze)
            .unwrap_or(false)
        && !snap
            .current_hand
            .as_ref()
            .and_then(|h| h.is_mao_de_ferro)
            .unwrap_or(false)
        && snap
            .current_hand
            .as_ref()
            .and_then(|h| h.mao_de_onze_team)
            == Some(my_team);

    let hand_box = gtk::Box::new(
        if vertical_cards {
            gtk::Orientation::Vertical
        } else {
            gtk::Orientation::Horizontal
        },
        if vertical_cards { -30 } else { -20 },
    );
    if let Some(hand) = player.hand.as_ref() {
        for card in hand {
            if reveal_partner_hand && !card.rank.is_empty() {
                hand_box.append(&create_card_widget(Some(card), locale));
            } else {
                hand_box.append(&create_card_widget(None, locale));
            }
        }
    } else {
        for _ in 0..3 {
            hand_box.append(&create_card_widget(None, locale));
        }
    }
    container.append(&hand_box);

    if !trick_piles.is_empty() {
        container.append(&monte_piles_widget(trick_piles, gtk::Align::Center, locale));
    }
}

fn monte_piles_widget(piles: &[models::TrickPile], align: gtk::Align, locale: Locale) -> gtk::Box {
    let label = gtk::Label::new(Some(text(locale, "pile")));
    label.add_css_class("team-role-pill");
    let stacks = gtk::Box::new(gtk::Orientation::Horizontal, 8);
    stacks.set_halign(gtk::Align::Center);

    for pile in piles {
        let pile_box = gtk::Box::new(gtk::Orientation::Vertical, 4);
        pile_box.set_halign(gtk::Align::Center);

        let round_lbl = gtk::Label::new(Some(&format!(
            "{} {}",
            text(locale, "trick"),
            pile.round.unwrap_or(0).max(1)
        )));
        round_lbl.add_css_class("team-role-pill");
        pile_box.append(&round_lbl);

        let stack = gtk::Box::new(gtk::Orientation::Horizontal, -10);
        let shown = pile
            .cards
            .as_ref()
            .map(|c| c.len())
            .unwrap_or(0)
            .max(1)
            .min(4);
        for _ in 0..shown {
            let card = create_card_widget(None, locale);
            card.set_size_request(28, 40);
            stack.append(&card);
        }
        pile_box.append(&stack);
        stacks.append(&pile_box);
    }
    let outer = gtk::Box::new(gtk::Orientation::Vertical, 6);
    outer.set_halign(align);
    outer.append(&label);
    outer.append(&stacks);
    outer
}

fn trick_piles_for_player(snapshot: &GameSnapshot, player_id: i32) -> Vec<models::TrickPile> {
    snapshot
        .trick_piles
        .as_ref()
        .map(|piles| {
            piles
                .iter()
                .filter(|pile| pile.winner == Some(player_id))
                .cloned()
                .collect()
        })
        .unwrap_or_default()
}

fn role_badge_for(player_id: i32, snap: &GameSnapshot) -> Option<String> {
    let hand = snap.current_hand.as_ref()?;
    let n = snap.num_players.unwrap_or(2).max(2);
    let dealer = hand.dealer?;
    if player_id == dealer {
        return Some("🃏".to_string());
    }
    if player_id == (dealer + 1).rem_euclid(n) {
        return Some("✋".to_string());
    }
    if n == 4 && player_id == (dealer + n - 1).rem_euclid(n) {
        return Some("🦶".to_string());
    }
    None
}

fn next_stake(s: i32) -> i32 {
    match s {
        1 => 3,
        3 => 6,
        6 => 9,
        9 => 12,
        _ => s,
    }
}

fn raise_label_for(stake: i32, locale: Locale) -> String {
    match (locale, stake) {
        (Locale::EnUs, 3) => "TRUCO!",
        (Locale::EnUs, 6) => "SIX!",
        (Locale::EnUs, 9) => "NINE!",
        (Locale::EnUs, 12) => "TWELVE!",
        (_, 3) => "TRUCO!",
        (_, 6) => "SEIS!",
        (_, 9) => "NOVE!",
        (_, 12) => "DOZE!",
        _ => "TRUCO!",
    }
    .to_string()
}

fn localized_suit_name<'a>(suit: &'a str, locale: Locale) -> &'a str {
    let key = match suit {
        "Ouros" => "suit-Ouros",
        "Espadas" => "suit-Espadas",
        "Copas" => "suit-Copas",
        "Paus" => "suit-Paus",
        _ => return suit,
    };
    let translated = text(locale, key);
    if translated.is_empty() {
        suit
    } else {
        translated
    }
}

fn create_card_widget(card_opt: Option<&models::Card>, locale: Locale) -> gtk::Box {
    let container = gtk::Box::new(gtk::Orientation::Vertical, 0);
    container.set_size_request(86, 124);

    if let Some(card) = card_opt.filter(|c| !c.rank.is_empty()) {
        container.add_css_class("card");
        container.set_tooltip_text(Some(&format!(
            "{} {} {}",
            card.rank,
            text(locale, "card-of"),
            localized_suit_name(&card.suit, locale)
        )));
        if card.is_red() {
            container.add_css_class("card-red");
        }

        let top_str = format!(
            "<span size='large'><b>{}</b></span>\n{}",
            glib::markup_escape_text(&card.rank),
            card.suit_symbol()
        );
        let top_lbl = gtk::Label::new(None);
        top_lbl.set_markup(&top_str);
        top_lbl.set_halign(gtk::Align::Start);
        top_lbl.set_valign(gtk::Align::Start);
        top_lbl.set_margin_top(8);
        top_lbl.set_margin_start(8);

        let center_lbl = gtk::Label::new(None);
        center_lbl.set_markup(&format!(
            "<span size='32000'><b>{}</b></span>",
            card.suit_symbol()
        ));
        center_lbl.set_vexpand(true);

        let bottom_lbl = gtk::Label::new(None);
        bottom_lbl.set_markup(&top_str);
        bottom_lbl.set_halign(gtk::Align::End);
        bottom_lbl.set_valign(gtk::Align::End);
        bottom_lbl.set_margin_bottom(8);
        bottom_lbl.set_margin_end(8);

        container.append(&top_lbl);
        container.append(&center_lbl);
        container.append(&bottom_lbl);
    } else {
        container.add_css_class("card-back");
    }

    container
}

const MATCH_TARGET_POINTS: i32 = 12;

fn clamped_match_points(points: i32) -> i32 {
    points.clamp(0, MATCH_TARGET_POINTS)
}

fn score_progress_fraction(points: i32) -> f64 {
    f64::from(clamped_match_points(points)) / f64::from(MATCH_TARGET_POINTS)
}

fn build_score_hud_card(team_label: &str, points: i32, prev_points: i32, is_friendly: bool) -> gtk::Box {
    let clamped = clamped_match_points(points);
    let prev_clamped = clamped_match_points(prev_points);
    let delta = if clamped > prev_clamped {
        clamped - prev_clamped
    } else {
        0
    };
    let is_match_point = clamped >= MATCH_TARGET_POINTS - 1;

    let card = gtk::Box::new(gtk::Orientation::Vertical, 6);
    card.add_css_class("score-hud");
    card.add_css_class(if is_friendly {
        "score-hud-us"
    } else {
        "score-hud-them"
    });
    if is_match_point {
        card.add_css_class("score-hud-matchpoint");
    }

    let head = gtk::Box::new(gtk::Orientation::Horizontal, 10);
    let team_lbl = gtk::Label::new(None);
    team_lbl.set_markup(&format!(
        "<span size='small' weight='bold'>{}</span>",
        glib::markup_escape_text(&team_label.to_uppercase())
    ));
    team_lbl.set_halign(gtk::Align::Start);
    team_lbl.set_hexpand(true);
    team_lbl.add_css_class("score-hud-team");

    let pts_lbl = gtk::Label::new(None);
    pts_lbl.set_markup(&format!(
        "<span size='20000' weight='heavy'>{}</span><span size='small' alpha='60%'>/{}</span>",
        clamped, MATCH_TARGET_POINTS
    ));
    pts_lbl.set_halign(gtk::Align::End);
    head.append(&team_lbl);
    if delta > 0 {
        let delta_lbl = gtk::Label::new(Some(&format!("+{delta}")));
        delta_lbl.add_css_class("score-delta-badge");
        head.append(&delta_lbl);
    }
    head.append(&pts_lbl);
    card.append(&head);

    // Road to 12: 12 beans grouped 3·3·3·3
    let beans_row = gtk::Box::new(gtk::Orientation::Horizontal, 6);
    beans_row.set_halign(gtk::Align::Center);
    beans_row.add_css_class("score-beans");
    for group in 0..4 {
        let group_box = gtk::Box::new(gtk::Orientation::Horizontal, 3);
        for offset in 0..3 {
            let idx = group * 3 + offset;
            let pip = gtk::Box::new(gtk::Orientation::Horizontal, 0);
            pip.set_size_request(7, 7);
            pip.add_css_class("score-bean");
            if idx < clamped {
                pip.add_css_class("score-bean-filled");
                if delta > 0 && idx >= prev_clamped {
                    pip.add_css_class("score-bean-new");
                }
                if is_match_point {
                    pip.add_css_class("score-bean-gold");
                } else if is_friendly {
                    pip.add_css_class("score-bean-us");
                } else {
                    pip.add_css_class("score-bean-them");
                }
            } else {
                pip.add_css_class("score-bean-empty");
            }
            group_box.append(&pip);
        }
        beans_row.append(&group_box);
    }
    card.append(&beans_row);

    let bar = gtk::ProgressBar::new();
    bar.set_fraction(score_progress_fraction(clamped));
    bar.set_tooltip_text(Some(&format!(
        "{}: {}/{}",
        team_label, clamped, MATCH_TARGET_POINTS
    )));
    bar.add_css_class("score-progress");
    bar.add_css_class(if is_match_point {
        "score-progress-gold"
    } else if is_friendly {
        "score-progress-us"
    } else {
        "score-progress-them"
    });
    card.append(&bar);

    card
}

fn resolve_truco_hotkey(
    ch: char,
    actions: &ActionSnapshot,
    pending_raise_to: i32,
) -> Option<&'static str> {
    if actions.must_respond {
        match ch {
            'a' if actions.can_accept => Some("accept"),
            't' | 's' if actions.can_ask_or_raise && pending_raise_to < MATCH_TARGET_POINTS => {
                Some("truco")
            }
            'r' | 'c' if actions.can_refuse => Some("refuse"),
            _ => None,
        }
    } else if ch == 't' && actions.can_ask_or_raise {
        Some("truco")
    } else {
        None
    }
}

#[cfg(test)]
mod score_road_tests {
    use super::*;

    #[test]
    fn road_to_12_clamps_and_computes_fraction() {
        assert_eq!(clamped_match_points(-3), 0);
        assert_eq!(clamped_match_points(6), 6);
        assert_eq!(clamped_match_points(18), 12);
        assert!((score_progress_fraction(0) - 0.0).abs() < 1e-9);
        assert!((score_progress_fraction(6) - 0.5).abs() < 1e-9);
        assert!((score_progress_fraction(12) - 1.0).abs() < 1e-9);
    }

    #[test]
    fn dispute_hotkeys_map_accept_raise_and_fold() {
        let respond = ActionSnapshot {
            local_player_id: 0,
            local_team: 0,
            can_play_card: false,
            can_play_face_down: false,
            can_ask_or_raise: true,
            must_respond: true,
            can_accept: true,
            can_refuse: true,
            can_new_hand: false,
            can_close_session: true,
        };
        assert_eq!(resolve_truco_hotkey('a', &respond, 3), Some("accept"));
        assert_eq!(resolve_truco_hotkey('t', &respond, 3), Some("truco"));
        assert_eq!(resolve_truco_hotkey('s', &respond, 3), Some("truco"));
        assert_eq!(resolve_truco_hotkey('r', &respond, 3), Some("refuse"));
        assert_eq!(resolve_truco_hotkey('c', &respond, 3), Some("refuse"));
        assert_eq!(resolve_truco_hotkey('t', &respond, 12), None);
    }
}
