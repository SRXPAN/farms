"""Studio locators live in a subpackage to avoid shadowing Python's selectors module."""

CHALLENGE = (
    'iframe[src*="captcha" i]:visible, #captcha_container:visible, '
    'input[autocomplete="one-time-code"]:visible, input[type="password"]:visible, '
    '[data-e2e="login-modal"]:visible, [id*="captcha_verify"]:visible'
)
UPLOAD = 'input[type="file"][accept*="video"], input[type="file"][accept*="mp4"], input[type="file"]'
YT = {
    "session": "#create-icon:visible, ytcp-button#create-button:visible, #create-button:visible",
    "create": "#create-icon:visible, #create-button:visible",
    "upload": '#text-item-0:visible, tp-yt-paper-item:has-text("Upload videos"):visible',
    "title": "ytcp-social-suggestions-textbox#title-textarea #textbox, #title-textarea [contenteditable=true]",
    "description": "#description-textarea #textbox, #description-textarea [contenteditable=true]",
    "audience": '[name="VIDEO_MADE_FOR_KIDS_NOT_MFK"]',
    "next": '#next-button:visible, button:text-is("Next"):visible',
    "done": '#done-button:visible, button:text-is("Save"):visible, button:text-is("Publish"):visible',
    "checks": "text=/Checks complete|No issues found|Checks finished|Перевірки завершено/i",
    "link": 'ytcp-video-info a[href*="youtu"], #video-url a, a[href*="youtu.be/"]',
    "success": "ytcp-video-share-dialog:visible, "
    ':text-matches("Video (published|saved)|Відео (опубліковано|збережено)", "i"):visible',
}
TT = {
    "session": '[data-e2e="creator-center"]:visible, a[href*="/tiktokstudio/content"]:visible, '
    'button:has-text("Select video"):visible',
    "caption": '.public-DraftEditor-content[contenteditable=true], [data-e2e="caption-editor"] [contenteditable=true], '
    "[contenteditable=true][role=textbox]",
    "privacy": '[data-e2e="privacy-select"]:visible, [data-e2e="video-privacy"]:visible, '
    '[role="combobox"]:text-matches("^(Everyone|Only you|Friends)$"):visible',
    "uploaded": "text=/Upload complete|Uploaded|Checks complete|No issues detected|Завантажено/i",
    "busy": '[role=progressbar]:visible, [data-e2e="upload-progress"]:visible, :text("Checking your video"):visible',
    "post": 'button[data-e2e="post_video_button"]:visible, button:text-is("Post"):visible',
    "draft": 'button[data-e2e="save_draft_button"]:visible, button:text-is("Save draft"):visible, '
    'button:text-is("Save as draft"):visible',
    "draft_saved": "text=/Draft saved|Saved to drafts|Чернетку збережено/i",
    "success": "text=/Video posted|Your video has been uploaded|Your video has been posted|Відео опубліковано/i",
    "link": '[role="dialog"] a[href*="/video/"], [data-e2e="post-success"] a[href*="/video/"]',
}

YT_RADIO = 'tp-yt-paper-radio-button[name="{name}"], [role=radio][name="{name}"]'

TT_OPTION = '[role="option"]:text-is("{label}"), [role="option"]:has(:text-is("{label}"))'
