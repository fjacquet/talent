# ADR-017 : des bibliothèques pour la sécurité

## Statut

Acceptée.

## Contexte

Du code de sécurité écrit par nous est du code dont nous cherchons seuls les trous. Nous préférons des
bibliothèques entretenues, et n'écrivons que ce qui les relie à Talent.

## Décision

- Accès au réseau interne : `code.dny.dev/ssrf` juge chaque adresse au moment de la connexion, pour les
  logos et les cours. Ses listes viennent de l'IANA. Nous fixons le port 443 et ajoutons
  `168.63.129.16`, par où Azure joint sa plateforme.
- Limites d'essais : `go-chi/httprate`, fenêtre glissante, en mémoire. Nous donnons la clé : l'adresse
  derrière le reverse proxy, le compte ou la famille.
- Sessions : `alexedwards/scs` fait le jeton, son empreinte, la durée et le cookie. Le magasin est le
  nôtre, sur notre table : qui, quelle clé et quel appareil restent des colonnes.

## Conséquences

- Bien : les listes d'adresses, les compteurs et les jetons ne sont plus notre code.
- Bien : les sessions ouvertes le restent, la table ne change pas.
- Une limite n'a plus de nombre maximal de clients : ses comptes disparaissent après deux fenêtres. Un
  million d'adresses dans la même minute occupent environ 36 Mo, au plus le double.
- `httprate` et `scs` comptent le temps sur l'horloge du système. Le magasin de sessions reporte la durée
  sur celle du service.
- Le magasin n'insère qu'une session neuve : une session retirée pendant une requête ne revient pas.

## Alternatives écartées

- `doyensec/safeurl` : elle apporte son propre client, alors que `ssrf` se place dans le nôtre.
- `sethvargo/go-limiter`, `ulule/limiter` : rien de plus pour nous, et `ulule` avance peu.
- `scs/pgxstore` : sa table ne sait pas de qui est une session.
