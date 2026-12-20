# Tester Wii Karaoke U dans Cemu avec le serveur local

1. **Redirection DNS locale (pour Cemu sur le même PC)** :
   Ajoutez les lignes de `cemu/hosts_wku.txt` dans `C:\Windows\System32\drivers\etc\hosts` (en Administrateur) :
   ```text
   127.0.0.1 ssl.wahp.wah.wup.app.nintendo.net
   ```
   *(Optionnel : ajoutez `127.0.0.1 account.pretendo.cc` si vous voulez aussi utiliser l'endpoint local `/v1/api/provider/nex_token/@me` sans passer par Pretendo.)*

2. **Configuration réseau Cemu** :
   - Copiez `cemu/network_services.xml` dans le dossier de Cemu (ou sélectionnez **Pretendo** dans *Options → General Settings → Account → Network Service* si vous utilisez votre compte Pretendo pour l'auth).
   - Dans Cemu, activez **Online mode** dans *Options → General Settings → Account*.

3. **Démarrer le serveur local** :
   ```powershell
   go run ./cmd/server
   ```
   Vérifiez que les 4 listeners démarrent bien :
   - `0.0.0.0:40000` (NEX Auth UDP)
   - `0.0.0.0:40001` (NEX Secure UDP)
   - `0.0.0.0:8080` (CDN HTTP)
   - `0.0.0.0:443` (WAHP HTTPS)

4. **Lancer Wii Karaoke U dans Cemu** :
   Observez les lignes `[WAHP] ...` et `[NEX] ...` dans la console du serveur pour capturer les requêtes exactes du jeu.
