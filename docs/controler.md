# Contrôler un compte avec la banque

Une fois par mois, vérifiez que Talent et la banque disent la même chose. Il faut le droit
d'édition sur le compte.

## Faire le contrôle

1. Ouvrez le compte, puis **Contrôler avec la banque**.
2. Indiquez la date de fin du relevé et le solde final écrit par la banque. Après un import, Talent
   propose les deux : vérifiez-les.
3. Cochez les opérations qui figurent sur le relevé. Celles qui viennent de la banque sont déjà
   cochées. Vos coches sont enregistrées : vous pouvez vous arrêter et reprendre plus tard.
4. Regardez l'**écart avec la banque**. Le solde initial plus les opérations cochées doit donner le solde
   final. Le solde initial est celui du relevé précédent ; la première fois, le solde de départ du compte.
5. À zéro, touchez **Valider le relevé**.

Si l'écart reste, cherchez d'abord l'opération oubliée ou saisie deux fois. En dernier recours,
**Créer un ajustement** ajoute une opération « Ajustement de solde », visible comme les autres.
Talent ne le fait jamais sans vous.

La validation est refusée tant qu'une ligne de la banque de la période n'est pas entièrement reliée
à des opérations, ou qu'une opération cochée n'est reliée qu'en partie.

## Espèces

Pour un compte « Espèces » ou « Bien », il n'y a pas de relevé : comptez l'argent, indiquez la date et le solde
constaté. Toutes les opérations sont déjà cochées ; un ajustement comble l'écart.

## Ce qui est verrouillé ensuite

- Le montant, le compte et les dates des opérations validées ne changent plus. La catégorie, le
  tiers et la note restent modifiables.
- Aucune opération avec une date comptable dans une période vérifiée, ou avant la première, ne peut être
  ajoutée. Une
  dépense saisie après coup, sans date comptable, est acceptée : elle attend le relevé suivant.
- Le solde de départ du compte ne change plus.
- Un compte avec un relevé validé ne peut pas être supprimé.

## Corriger un relevé validé

Un titulaire du compte peut **déverrouiller** le relevé le plus récent. Il redevient un brouillon :
corrigez, puis validez à nouveau. Pour un relevé plus ancien, déverrouillez d'abord les suivants et
abandonnez le brouillon ouvert.

## Il manque un relevé

Si votre fichier ne commence pas au solde du dernier relevé validé, Talent le signale : importez la
période manquante avant de continuer.
