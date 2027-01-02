# Quick Start

This guide will help you set up Alma and start your first conversation in under 5 minutes.

## Step 1: Add a Provider

Before you can chat, you need to configure at least one AI provider.

1. Open Alma
2. Click the **Settings** icon (⚙️) in the sidebar or press `Cmd+,` (macOS) / `Ctrl+,` (Windows)
3. Navigate to **Providers**
4. Choose your provider in the list

### Example: Setting up OpenAI

1. Choose **OpenAI** in the list
2. Paste your OpenAI API key: it is saved by itself, and the provider is switched on
3. Click **Fetch** beside **Models**
4. Switch on the models you want to use

::: tip Getting an API Key
- **OpenAI**: Visit [platform.openai.com/api-keys](https://platform.openai.com/api-keys)
- **Anthropic**: Visit [console.anthropic.com](https://console.anthropic.com)
- **Google AI**: Visit [aistudio.google.com/apikey](https://aistudio.google.com/apikey)
:::

::: tip Already using Claude Code or Codex?
You can start without an API key: switch the sidebar to its agents side and use the login they already have. Follow [example one](/guide/examples).
:::

## Step 2: Tool Model (you can skip this)

The tool model does small jobs in the background: titles, memory, choosing tools. When none is set, Alma picks a fast, inexpensive one from the OpenAI, Anthropic or Google provider you have switched on. If you only use other providers, choose one yourself.

To choose it yourself:

1. Go to **Settings** → **General**: **Tool model** is the first row
2. Select a fast model that does not reason (e.g., `gpt-4o-mini` or `claude-haiku-4-5`). A slow, expensive one holds up every reply
3. Click **Test model** to see whether it is fast enough

::: tip
See [Tool model](/settings/general#tool-model) for how to choose one, and how Alma picks by itself.
:::

## Step 3: Select a Chat Model

Click the model's name in the message box and choose one from the list. You can switch at any point in a chat.

## Step 4: Start Chatting

1. Type your message in the input box at the bottom
2. Press **Enter** to send (or **Shift+Enter** for a new line)
3. Watch the AI response stream in real-time

## Step 5: Enable Features (Optional)

### Enable Memory

Memory allows Alma to remember information across conversations.

1. Go to **Settings** → **Memory**
2. Toggle **Enable Memory** on
3. Configure retrieval settings as needed

### Tools

Tools let the AI search the web, read and write files, and run commands. A new chat starts on **Auto**: Alma chooses the tools that fit your message, so there is nothing to switch on.

Alma may ask you before it runs a command. To limit which tools it may use, click **+** in the message box, then **Tools & Skills**.

### Select a Project

A project lets the chat work in one of your folders.

1. Click the folder icon (**Select project**) in the message box
2. Pick a project, or select a folder
3. The AI can now read and write files in that folder

## Keyboard Shortcuts

| Action | macOS | Windows |
|--------|-------|---------|
| New Chat | `Cmd+N` | `Ctrl+N` |
| Settings | `Cmd+,` | `Ctrl+,` |
| Toggle Sidebar | `Cmd+B` | `Ctrl+B` |
| Search Threads | `Cmd+F` | `Ctrl+F` |
| Send Message | `Enter` | `Enter` |
| New Line | `Shift+Enter` | `Shift+Enter` |

## Next Steps

- [Three examples to follow](/guide/examples) - From one code change to a summary every morning
- [Learn about the Chat Interface](/guide/chat)
- [Explore all Features](/features/)
- [Configure more Providers](/providers/)
- [Customize Settings](/settings/)
