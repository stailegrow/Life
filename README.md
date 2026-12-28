<p align="center"><img src="clients/macos/Resources/AppIcon-master.png" width="72" alt=""></p>
<h1 align="center">Life VPN</h1>
<p align="center"><strong>Своя подписка на телефоне и компьютере. Своя панель для управления узлами.</strong><br>
<sub>macOS · Windows · Android · Android TV / Google TV · Self-hosted panel</sub></p>
<p align="center"><strong>Клиенты Life 3.4.0</strong> · Панель 3.3.0</p>
<p align="center"><a href="#скачать">Скачать</a> · <a href="#интерфейс">Посмотреть интерфейс</a> · <a href="#телевизор">Телевизор</a> · <a href="#панель">Серверная панель</a> · <a href="#разработка">Исходники</a></p>

## Скачать

| Устройство | Скачать Life 3.4.0 | Релиз и проверка |
|:--|:--|:--|
| **Mac** · macOS 14+ · Apple Silicon / Intel | [Скачать ZIP](https://github.com/stailegrow/Life/releases/download/macos-v3.4.0/LifeVPN-3.4.0.zip) | [Релиз](https://github.com/stailegrow/Life/releases/tag/macos-v3.4.0) · [SHA-256](https://github.com/stailegrow/Life/releases/download/macos-v3.4.0/LifeVPN-3.4.0.zip.sha256) · [Подпись](https://github.com/stailegrow/Life/releases/download/macos-v3.4.0/LifeVPN-3.4.0.zip.sig) |
| **ПК** · Windows 10/11 · x64 | [Установщик EXE](https://github.com/stailegrow/Life/releases/download/windows-v3.4.0/LifeVPN-Setup-3.4.0.exe) · [Portable ZIP](https://github.com/stailegrow/Life/releases/download/windows-v3.4.0/LifeVPN-3.4.0-x64.zip) | [Релиз](https://github.com/stailegrow/Life/releases/tag/windows-v3.4.0) · [Подпись установщика](https://github.com/stailegrow/Life/releases/download/windows-v3.4.0/LifeVPN-Setup-3.4.0.exe.sig) |
| **Телефон, планшет, Fold** · Android 7+ · ARM64 | [Скачать APK](https://github.com/stailegrow/Life/releases/download/android-v3.4.0/LifeVPN-3.4.0.apk) | [Релиз](https://github.com/stailegrow/Life/releases/tag/android-v3.4.0) |
| **Телевизор** · Android TV / Google TV · ARM64 / ARMv7 | [Скачать TV APK](https://github.com/stailegrow/Life/releases/download/android-tv-v3.4.0/LifeVPN-TV-3.4.0.apk) | [Релиз](https://github.com/stailegrow/Life/releases/tag/android-tv-v3.4.0) |

**Первое подключение.** Выберите файл для своего устройства. Добавьте собственную подписку, выберите узел и включите VPN. На телефоне QR-код подписки можно отсканировать камерой, на телевизор подписку можно передать [с телефона по QR](#телевизор). Доступ к VPN-серверам в загрузку не входит.

**Уже пользуетесь Life?** Переходная версия 3.4.0 доступна и в прежних репозиториях macOS, Windows и Android; файлы и контрольные суммы совпадают с новым единым репозиторием. Установленные приложения могут обновиться привычным способом. Все дальнейшие версии будут размещаться здесь. [Как работает переход](docs/MIGRATION.md).

## Интерфейс

### На компьютере

В главном окне видны выбранный узел и состояние соединения. Чтобы сменить узел, откройте быстрый поиск: <kbd>⌘</kbd> + <kbd>K</kbd> на Mac или <kbd>Ctrl</kbd> + <kbd>K</kbd> в Windows.

<table>
<tr><th width="50%">macOS</th><th width="50%">Windows</th></tr>
<tr><td><a href="docs/screenshots/macos-home-3.3.1.png"><img src="docs/screenshots/thumbs/macos-home-3.3.1.jpg" width="450" alt="Главное окно Life VPN на macOS"></a></td><td><a href="docs/screenshots/windows-home-3.3.1.png"><img src="docs/screenshots/thumbs/windows-home-3.3.1.jpg" width="450" alt="Главное окно Life VPN на Windows"></a></td></tr>
</table>

<details>
<summary>Настройки macOS и Windows рядом</summary>
<br>
<table>
<tr><th width="50%">macOS</th><th width="50%">Windows</th></tr>
<tr><td><a href="docs/screenshots/macos-settings-3.3.1.png"><img src="docs/screenshots/thumbs/macos-settings-3.3.1.jpg" width="450" alt="Окно настроек клиента macOS"></a></td><td><a href="docs/screenshots/windows-settings-3.3.1.png"><img src="docs/screenshots/thumbs/windows-settings-3.3.1.jpg" width="450" alt="Окно настроек клиента Windows"></a></td></tr>
</table>
</details>

### На телефоне

В Android-клиенте блок подключения можно оставить сверху или опустить под большой палец: **Настройки → Поведение → Блок подключения внизу**. Выбор сохраняется. Внизу переключаются вкладки; выбранная иконка поднимается вместе со световым контуром.

<p align="center">
<a href="docs/screenshots/android-home-3.3.2.png"><img src="docs/screenshots/thumbs/android-home-3.3.2.jpg" width="33%" alt="Android 3.3.2: главный экран с навигацией и выбором узла"></a>
&nbsp;
<a href="docs/screenshots/android-settings-3.3.2.png"><img src="docs/screenshots/thumbs/android-settings-3.3.2.jpg" width="33%" alt="Android 3.3.2: настройки и выбор темы"></a>
</p>

### Планшеты и складные устройства

**Android 3.4.0 · адаптивный интерфейс.** Снимки из согласованной UI-сборки 3.3.3. Перестраиваемый интерфейс вместо растянутой телефонной версии: широкая композиция и двухколоночное меню узлов на планшете, портретный режим и раздельные области по сгибу складного экрана. В эту сборку также включены отправка подписки на TV через одноразовый QR и переходный механизм проверки обновлений в старом и новом репозиториях. 114 локальных тестов пройдены; настоящее подключение и QR-передача на устройствах ещё проверяются.

<a href="docs/screenshots/android-3.3.3-tablet-landscape-preview.png"><img src="docs/screenshots/thumbs/android-3.3.3-tablet-landscape-preview.jpg" width="100%" alt="Life VPN Android 3.3.3: альбомный планшетный интерфейс"></a>

<p align="center">
<a href="docs/screenshots/android-3.3.3-tablet-portrait-preview.png"><img src="docs/screenshots/thumbs/android-3.3.3-tablet-portrait-preview.jpg" width="38%" alt="Life VPN Android 3.3.3: портретный планшет"></a>
&nbsp;
<a href="docs/screenshots/android-3.3.3-book-fold-preview.png"><img src="docs/screenshots/thumbs/android-3.3.3-book-fold-preview.jpg" width="45%" alt="Life VPN Android 3.3.3: раздельная композиция на складном экране"></a>
</p>

### Телевизор

**Android TV / Google TV · 3.4.0 · первый официальный подписанный релиз.** Вместо растянутого экрана телефона здесь боковое меню и сетка узлов. На снимке ниже показан интерфейс предыдущего UI-предпросмотра tv.1 в Full HD; нажатие открывает оригинал 1920 × 1080.

<a href="docs/screenshots/android-tv-preview-3.3.2-tv.1.png"><img src="docs/screenshots/thumbs/android-tv-preview-3.3.2-tv.1.jpg" width="100%" alt="Интерфейс Life для Android TV: слева навигация, справа карточки узлов"></a>

**Передача подписки с телефона по QR.** Откройте добавление подписки на телевизоре: появится одноразовый QR-код. На телефоне в Life откройте «Узлы» → «Передать подписку на ТВ», отсканируйте код, выберите подписки и подтвердите импорт на телевизоре. Телефон и телевизор должны быть в одной частной сети (TV может быть подключён Ethernet, телефон — Wi-Fi); гостевая изоляция устройств блокирует обмен. QR на снимке демонстрационный, намеренно просрочен, не содержит действующей подписки. Снимок из UI-предпросмотра tv.2.

<a href="docs/screenshots/android-tv-pairing-demo-tv.2.png"><img src="docs/screenshots/android-tv-pairing-demo-tv.2.png" width="100%" alt="Демонстрационный QR передачи подписки с телефона на телевизор"></a>

[TV APK 3.4.0](https://github.com/stailegrow/Life/releases/download/android-tv-v3.4.0/LifeVPN-TV-3.4.0.apk) подписан издателем для ARM64/ARMv7; прошли 114 JVM-тестов. Предыдущая debug-сборка прошла 62 проверенных семантических действия в Compose; это не тест физического пульта. Реальные D-pad/IME, камера телефона, обмен Ethernet/Wi-Fi и VPN на телевизоре требуют проверки на устройстве. Если вы устанавливали раннюю debug-версию TV, перед установкой официальной версии её нужно удалить (сертификат отличается), а подписку импортировать заново.

Все снимки в этой галерее получены из интерфейсов Life на демонстрационных данных: desktop 3.3.1, телефон 3.3.2, адаптивный Android 3.3.3 и TV-предпросмотры. Релиз 3.4.0 сохраняет показанное оформление; это не новые снимки каждого установленного пакета. [Происхождение изображений и оригиналы](docs/screenshots/).

## Панель

**Life Panel 3.3.0** позволяет администратору управлять узлами, клиентами и подписками на собственной инфраструктуре. Это отдельный компонент на базе [3x-ui](https://github.com/MHSanaei/3x-ui), с Xray-core 26.12.22. Чтобы пользоваться уже выданной подпиской, устанавливать панель не нужно.

[Исходный код Life Panel](panel/) доступен для изучения. Публичный установщик Life Panel пока не выпущен. Клиентский релиз 3.4.0 не обновляет серверную панель или серверы. Не используйте команды установки или самообновления upstream 3x-ui для работающей Life Panel: они предназначены для другой сборки.

## Разработка

Компоненты собираются по отдельности. Выберите нужную платформу:

| [macOS](clients/macos/) | [Windows](clients/windows/) | [Android](clients/android/) | [Android TV](clients/android-tv/README.TV.md) | [Панель](panel/) |
|:--|:--|:--|:--|:--|
| Swift | Electron + системный помощник | Kotlin / Compose | Kotlin / Compose · first release | Go + веб-интерфейс |

[Сборка и выпуск](BUILDING.md) · [Переход между каналами обновлений](docs/MIGRATION.md) · [Происхождение компонентов](docs/provenance/) · [Сторонние компоненты](THIRD_PARTY_NOTICES.md)

**Лицензии различаются.** Исходники клиентов доступны для чтения на условиях их собственных лицензий. Панель и её документация распространяются по GPL-3.0. [Условия по компонентам](LICENSE.md). Не прикладывайте к публичным отчётам ссылки на подписки, ключи или журналы с данными ваших узлов.
