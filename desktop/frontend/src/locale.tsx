import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { translate, type Language, type Translate } from "./messages";

export type LanguageChoice = Language | "auto";
const preferenceKey = "ts-inspector.language";

function storedChoice(): LanguageChoice {
  try {
    const value = localStorage.getItem(preferenceKey);
    if (value === "en" || value === "zh-CN") return value;
  } catch {
    // The language menu also works when the WebView has disabled storage.
  }
  return "auto";
}

function webViewLanguage(): Language {
  for (const tag of navigator.languages.length ? navigator.languages : [navigator.language]) {
    const base = tag.toLowerCase().split(/[-_]/)[0];
    if (base === "zh") return "zh-CN";
    if (base === "en") return "en";
  }
  return "en";
}

interface LanguageSettings {
  language: Language;
  choice: LanguageChoice;
  setChoice(choice: LanguageChoice): void;
  t: Translate;
}

const LanguageContext = createContext<LanguageSettings | null>(null);

export function LanguageProvider({ children }: { children: ReactNode }) {
  const [choice, setPreference] = useState(storedChoice);
  const [environment, setEnvironment] = useState<Language>();
  const [preferred, setPreferred] = useState(webViewLanguage);
  const language = choice === "auto" ? environment ?? preferred : choice;

  useEffect(() => {
    let active = true;
    void window.go?.main?.App?.EnvironmentLanguage?.().then(value => {
      if (active && (value === "en" || value === "zh-CN")) setEnvironment(value);
    }).catch(() => {
      // Standalone previews use the WebView's language preference.
    });
    const updateLanguage = () => setPreferred(webViewLanguage());
    window.addEventListener("languagechange", updateLanguage);
    return () => {
      active = false;
      window.removeEventListener("languagechange", updateLanguage);
    };
  }, []);

  useEffect(() => { document.documentElement.lang = language; }, [language]);

  function setChoice(next: LanguageChoice) {
    setPreference(next);
    try {
      localStorage.setItem(preferenceKey, next);
    } catch {
      // Keep the selection for this session.
    }
  }

  return <LanguageContext.Provider value={{
    language, choice, setChoice, t: (key, values) => translate(language, key, values),
  }}>{children}</LanguageContext.Provider>;
}

export function useLanguage() {
  const settings = useContext(LanguageContext);
  if (!settings) throw new Error("Missing language provider");
  return settings;
}
