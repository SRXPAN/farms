"""Match the pipeline's speech keys, including the regional English voice pools."""


def lang_key(language: str) -> str:
    tag = (language or "en").strip().lower().replace("_", "-")
    if tag == "en-gb" or tag.startswith("en-gb-"):
        return "en-gb"
    return tag.split("-", 1)[0]
