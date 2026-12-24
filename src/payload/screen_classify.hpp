#pragma once

// Pure screen name classifier matching NelMcp's ClassifyScreen categories.
// No Windows or game dependencies, so unit tests run standalone.

#include <cctype>
#include <string>
#include <string_view>

namespace screen_classify {

inline std::string to_lower(std::string_view s)
{
    std::string out;
    out.reserve(s.size());
    for (unsigned char c : s)
        out.push_back(static_cast<char>(std::tolower(c)));
    return out;
}

inline std::string_view classify(std::string_view screen_name)
{
    if (screen_name.empty() || screen_name == "none" || screen_name == "Unavailable")
        return "none";

    const std::string s = to_lower(screen_name);
    auto has = [&](std::string_view needle) { return s.find(needle) != std::string::npos; };

    if (has("hud"))
        return "hud";
    if (has("chat"))
        return "chat";
    if (has("form"))
        return "form";
    if (has("pause"))
        return "pause";
    if (has("loading") || has("progress") || has("connecting") || has("dimension_transition"))
        return "loading";
    if (has("chest") || has("inventory") || has("crafting") || has("furnace") || has("anvil") ||
        has("enchanting") || has("brewing") || has("hopper") || has("dropper") || has("dispenser") ||
        has("shulker") || has("barrel") || has("smoker") || has("blast_furnace") || has("smithing") ||
        has("grindstone") || has("loom") || has("cartography") || has("stonecutter") || has("beacon") ||
        has("trade") || has("horse"))
        return "container";
    if (has("start_screen") || has("play_screen") || has("settings") || has("main-menu") ||
        has("main_menu") || has("world_templates") || has("profile") || has("store") ||
        has("marketplace") || has("realms") || has("servers") || has("friends") ||
        has("create_world") || has("edit_world") || has("add_external_server") || has("select_world"))
        return "menu";
    return "other";
}

} // namespace screen_classify
